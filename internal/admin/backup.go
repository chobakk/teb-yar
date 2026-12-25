package admin

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"tebyar/internal/core"
)

const restoreWord = "بازیابی"

func registerBackup(a *core.App) {
	const perm = "backup.manage"
	a.HandleRaw("GET /api/backup", perm, backupStatus)
	a.HandleRaw("POST /api/backup", perm, manualBackup)
	a.HandleRaw("PUT /api/backup/settings", perm, putBackupSettings)
	a.HandleRaw("POST /api/backup/pick-folder", perm, pickFolder)
	a.HandleRaw("POST /api/backup/open-folder", perm, openFolder)
	a.HandleRaw("POST /api/backup/check", perm, checkBackup)
	a.HandleRaw("POST /api/backup/upload", perm, func(c *core.Ctx) (any, error) {
		path, err := receiveFile(c, ".db")
		if err != nil {
			return nil, err
		}
		if err := core.VerifyFile(path); err != nil {
			os.Remove(path)
			return nil, err
		}
		return core.M{"path": path}, nil
	})
	a.HandleRaw("POST /api/backup/restore", perm, restore)
	a.Handle("GET /api/data-health", perm, dataHealth)
}

// backupMu keeps backups, restores and updates from running into each other.
var backupMu sync.Mutex

// backupRules are the settings of the backup page.
var backupRules = map[string]rule{
	"backup_auto": {"پشتیبان خودکار", onOff}, "backup_keep": {"تعداد پشتیبان خودکار", between(3, 365)},
	"backup_dir": {"پوشهٔ پشتیبان", text(500, false)}, "backup_dir2": {"پوشهٔ دوم", text(500, false)},
	"update_auto_check": {"بررسی خودکار نسخهٔ جدید", onOff}, "update_token": {"توکن به‌روزرسانی", text(300, false)},
}

type folders struct{ Main, Second string }

func (f folders) list() []string {
	if f.Second == "" {
		return []string{f.Main}
	}
	return []string{f.Main, f.Second}
}

func readFolders(c *core.Ctx) folders {
	f := folders{c.Setting("backup_dir"), c.Setting("backup_dir2")}
	if f.Main == "" {
		f.Main = Hooks.DefaultBackupDir()
	}
	return f
}

func appFolders(a *core.App) (f folders, err error) {
	err = a.Do(0, func(c *core.Ctx) error { f = readFolders(c); return nil })
	return f, err
}

// checkFolder makes sure the folder can really be written to before it is accepted.
func checkFolder(dir string) (string, error) {
	dir = strings.Trim(strings.TrimSpace(dir), `"`)
	if !filepath.IsAbs(dir) {
		return "", core.Errf("مسیر کامل پوشه را بنویسید؛ مثل D:\\TebYar-Backup")
	}
	dir = filepath.Clean(dir)
	f, err := func() (*os.File, error) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		return os.CreateTemp(dir, "tebyar-test-*")
	}()
	if err != nil {
		return "", core.Errf("در پوشهٔ «%s» نمی‌توان فایل نوشت. اگر فلش یا هارد جداست، وصل بودن آن را بررسی کنید یا پوشهٔ دیگری انتخاب کنید.", dir)
	}
	f.Close()
	return dir, os.Remove(f.Name())
}

func putBackupSettings(c *core.Ctx) (any, error) {
	in := map[string]string{}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	for _, k := range []string{"backup_dir", "backup_dir2"} {
		if in[k] == "" {
			continue
		}
		dir, err := checkFolder(in[k])
		if err != nil {
			return nil, err
		}
		in[k] = dir
	}
	return nil, asUser(c, func(d *core.Ctx) error {
		if err := saveSettings(d, in, backupRules); err != nil {
			return err
		}
		if f := readFolders(d); f.Main == f.Second {
			return core.Errf("پوشهٔ دوم باید با پوشهٔ اصلی فرق داشته باشد. اگر رایانه خراب شود، نسخهٔ پوشهٔ دوم اطلاعات شما را نجات می‌دهد.")
		}
		return nil
	})
}

// asUser runs database work of a HandleRaw handler with the request's user and address, for the audit trail.
func asUser(c *core.Ctx, fn func(d *core.Ctx) error) error {
	return c.App.Do(c.User.ID, func(d *core.Ctx) error { d.R = c.R; return fn(d) })
}

// ---- making backups ----

var backupName = regexp.MustCompile(`^TebYar-(\d{4})-(\d\d)-(\d\d)-(\d\d)(\d\d)(?:-\d+)?\.db$`)

func newBackupPath(dir string, now time.Time) string {
	y, m, d := core.Jalali(now.Format("2006-01-02"))
	base := filepath.Join(dir, fmt.Sprintf("TebYar-%04d-%02d-%02d-%s", y, m, d, now.Format("1504")))
	path := base + ".db"
	for i := 2; ; i++ {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) || i > 100 {
			return path
		}
		path = fmt.Sprintf("%s-%d.db", base, i)
	}
}

// dataMark changes whenever the user changed something: signing in, exports and backups do not count.
const dataMark = `SELECT (SELECT COUNT(*) FROM idempotency_keys WHERE key NOT LIKE '% /api/logout %' AND key NOT LIKE '% /api/export/%')
	||'/'||(SELECT COALESCE(MAX(id),0) FROM audit_logs WHERE entity NOT IN('backup','program') AND action NOT IN('login','login_failed','logout'))`

// runBackup writes one verified copy into each folder and logs every attempt. The result is the first copy;
// the error is about the first folder, because a missing USB stick must not hide a good backup.
func runBackup(a *core.App, kind string, dirs []string) (first core.BackupInfo, firstErr error) {
	var mark string
	if err := a.Do(0, func(c *core.Ctx) (err error) { mark, err = c.Tx.Str(dataMark); return err }); err != nil {
		return first, err
	}
	for i, dir := range dirs {
		now := a.Now()
		info, err := a.BackupTo(newBackupPath(dir, now))
		msg := ""
		if err != nil {
			msg = "پشتیبان در پوشهٔ «" + dir + "» ساخته نشد. وصل بودن حافظه، فضای خالی و دسترسی پوشه را بررسی کنید."
			a.Log("error", "backup "+kind, err.Error())
			err = core.Errf("%s", msg)
		}
		logErr := a.Do(0, func(c *core.Ctx) error {
			if _, err := c.Tx.Insert("backup_log", core.M{"at": now.Format(stampFmt), "kind": kind, "path": info.Path, "size": info.Size, "sha256": info.SHA256, "ok": err == nil, "message": msg}); err != nil || msg != "" {
				return err
			}
			return errors.Join(c.SetSetting("backup_last", now.Format(stampFmt)), c.SetSetting("backup_mark", mark))
		})
		if i == 0 {
			if first, firstErr = info, err; err == nil {
				firstErr = logErr
			}
		}
		if err == nil && (kind == "start" || kind == "exit") {
			prune(a, dir)
		}
	}
	return first, firstErr
}

// prune deletes automatic backups beyond the newest ones. It only touches files that the log says this program
// made automatically and that still have the logged size.
func prune(a *core.App, dir string) {
	var rows []core.M
	var keep int64
	err := a.Do(0, func(c *core.Ctx) (err error) {
		keep = max(c.SettingInt("backup_keep"), 3)
		rows, err = c.Tx.Rows("SELECT path,size,kind FROM backup_log WHERE id IN (SELECT MAX(id) FROM backup_log WHERE ok=1 GROUP BY path) ORDER BY id DESC")
		return err
	})
	if err != nil {
		a.Log("error", "backup prune", err.Error())
		return
	}
	var kept int64
	for _, r := range rows {
		path := core.S(r, "path")
		if k := core.S(r, "kind"); filepath.Dir(path) != filepath.Clean(dir) || k != "start" && k != "exit" {
			continue
		}
		st, err := os.Stat(path)
		if err != nil || st.Size() != core.I(r, "size") || !backupName.MatchString(filepath.Base(path)) {
			continue
		}
		if kept++; kept > keep {
			if err := os.Remove(path); err != nil {
				a.Log("error", "backup prune", err.Error())
			}
		}
	}
}

// AutoBackup makes the automatic backup if one is due (kind: start, exit). At start that is once a day, on exit
// whenever data changed since the last backup. Never panics; failures are logged and returned.
func AutoBackup(a *core.App, kind string) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("پشتیبان خودکار ساخته نشد: %v", p)
			a.Log("error", "backup "+kind, err.Error())
		}
	}()
	backupMu.Lock()
	defer backupMu.Unlock()
	due := false
	var f folders
	err = a.Do(0, func(c *core.Ctx) error {
		f = readFolders(c)
		users, err := c.Tx.Int("SELECT COUNT(*) FROM users")
		if err != nil {
			return err
		}
		mark, err := c.Tx.Str(dataMark)
		if err != nil {
			return err
		}
		changed := c.Setting("backup_mark") != mark
		if kind == "start" {
			today, err := c.Tx.Int("SELECT COUNT(*) FROM backup_log WHERE ok=1 AND kind='start' AND substr(at,1,10)=?", c.Today())
			if err != nil {
				return err
			}
			changed = changed && today == 0
		}
		due = users > 0 && changed && c.Setting("backup_auto") == "1"
		return nil
	})
	if err != nil || !due {
		return err
	}
	_, err = runBackup(a, kind, f.list())
	return err
}

func manualBackup(c *core.Ctx) (any, error) {
	var in struct{ Dir string }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	f, err := appFolders(c.App)
	if err != nil {
		return nil, err
	}
	dirs := f.list()
	if in.Dir != "" {
		dir, err := checkFolder(in.Dir)
		if err != nil {
			return nil, err
		}
		dirs = []string{dir}
	}
	backupMu.Lock()
	defer backupMu.Unlock()
	info, err := runBackup(c.App, "manual", dirs)
	if err != nil {
		return nil, err
	}
	err = asUser(c, func(d *core.Ctx) error {
		d.Audit("backup", "backup", 0, "ساخت پشتیبان "+filepath.Base(info.Path), nil, core.M{"path": info.Path, "size": info.Size})
		return nil
	})
	return info, err
}

// ---- looking at backups ----

func backupStatus(c *core.Ctx) (any, error) {
	var f folders
	var last []core.M
	var byPath map[string]core.M
	out := core.M{}
	err := c.App.Do(0, func(d *core.Ctx) error {
		f = readFolders(d)
		mark, err := d.Tx.Str(dataMark)
		if err != nil {
			return err
		}
		out["changed"] = d.Setting("backup_mark") != mark
		out["token_set"] = d.Setting("update_token") != ""
		out["default_dir"] = Hooks.DefaultBackupDir()
		set := core.M{}
		for k := range backupRules {
			if k != "update_token" {
				set[k] = d.Setting(k)
			}
		}
		out["settings"] = set
		if last, err = d.Tx.Rows("SELECT at,kind,path,size,sha256,ok,message FROM backup_log ORDER BY id DESC LIMIT 2000"); err != nil {
			return err
		}
		out["log"] = last[:min(len(last), 100)]
		return nil
	})
	if err != nil {
		return nil, err
	}
	byPath = map[string]core.M{}
	for _, r := range last {
		if p := core.S(r, "path"); core.I(r, "ok") == 1 && byPath[p] == nil {
			byPath[p] = r
		}
	}
	files, dirs := []core.M{}, []core.M{}
	for i, dir := range f.list() {
		state := core.M{"dir": dir, "second": i == 1, "last_ok": "", "failed_at": "", "message": ""}
		for _, r := range last { // newest first
			if filepath.Dir(core.S(r, "path")) != filepath.Clean(dir) {
				continue
			}
			if core.I(r, "ok") == 1 {
				state["last_ok"] = r["at"]
				break
			}
			if state["failed_at"] == "" {
				state["failed_at"], state["message"] = r["at"], r["message"]
			}
		}
		list, err := findBackups(dir, c.App.Path, byPath)
		state["found"] = err == nil
		dirs, files = append(dirs, state), append(files, list...)
	}
	sort.SliceStable(files, func(i, j int) bool { return core.S(files[i], "at") > core.S(files[j], "at") })
	out["folders"], out["files"] = dirs, files
	return out, nil
}

func findBackups(dir, live string, log map[string]core.M) ([]core.M, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []core.M
	for _, e := range entries {
		name, path := e.Name(), filepath.Join(dir, e.Name())
		if e.IsDir() || !strings.HasPrefix(name, "TebYar") || filepath.Ext(name) != ".db" || path == filepath.Clean(live) {
			continue
		}
		st, err := e.Info()
		if err != nil {
			continue
		}
		at, kind := st.ModTime().Format(stampFmt), "unknown"
		if m := backupName.FindStringSubmatch(name); m != nil {
			n := make([]int, 6)
			for i := 1; i < 6; i++ {
				n[i], _ = strconv.Atoi(m[i])
			}
			at = core.JalaliToISO(n[1], n[2], n[3]) + " " + m[4] + ":" + m[5] + ":00"
		}
		if r := log[path]; r != nil {
			at, kind = core.S(r, "at"), core.S(r, "kind")
		}
		out = append(out, core.M{"path": path, "name": name, "dir": dir, "at": at, "size": st.Size(), "kind": kind})
	}
	return out, nil
}

// checkBackup reads the whole file, so the page asks for one file at a time.
func checkBackup(c *core.Ctx) (any, error) {
	var in struct{ Path string }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	in.Path = strings.Trim(strings.TrimSpace(in.Path), `"`)
	if err := core.VerifyFile(in.Path); err != nil {
		var ue *core.UserError
		if !errors.As(err, &ue) {
			return nil, err
		}
		return core.M{"ok": false, "message": ue.Msg}, nil
	}
	_, sum, err := core.HashFile(in.Path)
	if err != nil {
		return nil, err
	}
	var logged string
	err = c.App.Do(0, func(d *core.Ctx) (err error) {
		logged, err = d.Tx.Str("SELECT sha256 FROM backup_log WHERE ok=1 AND path=? ORDER BY id DESC LIMIT 1", in.Path)
		return err
	})
	if err == nil && logged != "" && logged != sum {
		return core.M{"ok": false, "message": "این فایل بعد از ساخته شدن تغییر کرده است."}, nil
	}
	return core.M{"ok": true, "message": "سالم"}, err
}

func pickFolder(c *core.Ctx) (any, error) {
	if Hooks.PickFolder == nil {
		return nil, core.Errf("پنجرهٔ انتخاب پوشه باز نشد. مسیر پوشه را دستی بنویسید.")
	}
	dir, err := Hooks.PickFolder("انتخاب پوشهٔ پشتیبان")
	if err != nil {
		return nil, core.Errf("پنجرهٔ انتخاب پوشه باز نشد. مسیر پوشه را دستی بنویسید.")
	}
	return core.M{"path": dir}, nil
}

func openFolder(c *core.Ctx) (any, error) {
	var in struct{ Second bool }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	f, err := appFolders(c.App)
	if err != nil {
		return nil, err
	}
	dir := f.Main
	if in.Second {
		dir = f.Second
	}
	if Hooks.OpenPath == nil || Hooks.OpenPath(dir) != nil {
		return nil, core.Errf("پوشهٔ «%s» باز نشد. شاید هنوز ساخته نشده یا حافظهٔ آن وصل نیست.", dir)
	}
	return nil, nil
}

// ---- restoring ----

const uploadPrefix = "tebyar-upload-"

// receiveFile stores the request body in a temporary file; restore and update delete it after use.
func receiveFile(c *core.Ctx, ext string) (string, error) {
	dropAbandoned()
	f, err := os.CreateTemp("", uploadPrefix+"*"+ext)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(f, c.R.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			return "", core.Errf("این فایل بزرگ‌تر از %d مگابایت است. به‌جای انتخاب فایل، مسیر کامل آن را بنویسید.", big.Limit>>20)
		}
		return "", core.Errf("فایل کامل خوانده نشد. فضای خالی دیسک را بررسی کنید و دوباره امتحان کنید.")
	}
	return f.Name(), nil
}

// dropAbandoned removes files that were chosen but never used: they may hold a copy of the shop's data.
func dropAbandoned() {
	old, _ := filepath.Glob(filepath.Join(os.TempDir(), uploadPrefix+"*"))
	for _, p := range old {
		os.Remove(p)
	}
}

func dropUpload(path string) {
	if strings.HasPrefix(filepath.Base(path), uploadPrefix) && filepath.Dir(path) == filepath.Clean(os.TempDir()) {
		os.Remove(path)
	}
}

// machineSettings describe this computer, so a restored file must not bring its old values back.
var machineSettings = []string{"backup_dir", "backup_dir2", "backup_auto", "backup_keep", "update_token", "update_auto_check", "backup_last"}

func restore(c *core.Ctx) (any, error) {
	var in struct{ Path, Confirm string }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	in.Path = strings.Trim(strings.TrimSpace(in.Path), `"`)
	if core.Norm(in.Confirm) != restoreWord {
		return nil, core.Errf("برای تأیید، کلمهٔ «%s» را بنویسید.", restoreWord)
	}
	if !filepath.IsAbs(in.Path) {
		return nil, core.Errf("مسیر کامل فایل پشتیبان را بنویسید؛ مثل D:\\TebYar-Backup\\TebYar-1405-10-05-1430.db")
	}
	if a, err := os.Stat(in.Path); err != nil {
		return nil, core.Errf("فایل «%s» پیدا نشد.", in.Path)
	} else if b, err := os.Stat(c.App.Path); err == nil && os.SameFile(a, b) {
		return nil, core.Errf("این فایل، اطلاعات فعلی برنامه است. یک فایل پشتیبان انتخاب کنید.")
	}
	defer dropUpload(in.Path)
	backupMu.Lock()
	defer backupMu.Unlock()
	var f folders
	var log []core.M
	keep := map[string]string{}
	err := c.App.Do(0, func(d *core.Ctx) (err error) {
		f = readFolders(d)
		for _, k := range machineSettings {
			keep[k] = d.Setting(k)
		}
		log, err = d.Tx.Rows("SELECT at,kind,path,size,sha256,ok,message FROM backup_log ORDER BY id")
		return err
	})
	if err != nil {
		return nil, err
	}
	now := c.App.Now()
	safety := newBackupPath(f.Main, now)
	if err := c.App.RestoreFrom(in.Path, safety); err != nil {
		var ue *core.UserError
		if errors.As(err, &ue) {
			return nil, core.Errf("%s اطلاعات فعلی شما دست نخورده است.", ue.Msg)
		}
		c.App.Log("error", "restore", err.Error())
		return nil, core.Errf("بازیابی انجام نشد و اطلاعات فعلی شما دست نخورده است. فضای خالی دیسک و دسترسی پوشهٔ «%s» را بررسی کنید.", f.Main)
	}
	size, sum, err := core.HashFile(safety)
	if err != nil {
		c.App.Log("error", "restore", err.Error())
	}
	log = append(log, core.M{"at": now.Format(stampFmt), "kind": "before-restore", "path": safety, "size": size, "sha256": sum, "ok": 1, "message": ""})
	name := filepath.Base(in.Path)
	if strings.HasPrefix(name, uploadPrefix) {
		name = "انتخاب‌شده"
	}
	err = c.App.Do(0, func(d *core.Ctx) error {
		d.R = c.R
		for _, q := range []string{"DELETE FROM sessions", "DELETE FROM backup_log"} {
			if _, err := d.Tx.Exec(q); err != nil {
				return err
			}
		}
		for _, r := range log {
			if _, err := d.Tx.Insert("backup_log", r); err != nil {
				return err
			}
		}
		for k, v := range keep {
			if err := d.SetSetting(k, v); err != nil {
				return err
			}
		}
		d.Audit("restore", "backup", 0, fmt.Sprintf("بازیابی اطلاعات از فایل %s توسط %s", name, c.User.FullName), nil, core.M{"path": in.Path, "safety_copy": safety})
		return nil
	})
	if err != nil {
		c.App.Log("error", "restore", err.Error())
		return nil, core.Errf("اطلاعات بازیابی شد ولی یک کار پایانی انجام نشد. برنامه را ببندید و دوباره باز کنید.")
	}
	return core.M{"safety_copy": safety}, nil
}

// ---- data health ----

func dataHealth(c *core.Ctx) (any, error) {
	result := func(err error) core.M {
		if err != nil {
			return core.M{"ok": false, "message": err.Error()}
		}
		return core.M{"ok": true, "message": ""}
	}
	file, err := c.Tx.Str("PRAGMA integrity_check(1)")
	if err == nil && file != "ok" {
		err = errors.New(file)
	}
	links, linkErr := c.Tx.Int("SELECT COUNT(*) FROM pragma_foreign_key_check")
	if linkErr == nil && links > 0 {
		linkErr = fmt.Errorf("%d ارتباط ناقص", links)
	}
	out := core.M{"books": result(c.CheckBooks()), "file": result(err), "links": result(linkErr), "at": c.Stamp()}
	if st, err := os.Stat(c.App.Path); err == nil {
		out["size"] = st.Size()
	}
	return out, nil
}
