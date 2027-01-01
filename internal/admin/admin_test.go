package admin

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
)

func setup(t *testing.T) (*core.App, *coretest.Client, string) {
	t.Helper()
	a := coretest.New(t)
	dir := filepath.Join(t.TempDir(), "TebYar-Backup")
	Hooks.DefaultBackupDir = func() string { return dir }
	current.progress, current.file, current.cancel = progress{}, "", nil
	Register(a)
	t.Cleanup(func() { coretest.Must(t, a, (*core.Ctx).CheckBooks) })
	return a, coretest.Login(t, a, "admin", "secret1"), dir
}

func wantError(t *testing.T, body, part string) {
	t.Helper()
	if !strings.Contains(body, part) {
		t.Fatalf("want error with %q, got %s", part, body)
	}
}

func get[T any](tc *coretest.Client, path string) T {
	var v T
	tc.Do("GET", path, nil, 200, &v)
	return v
}

func TestUsers(t *testing.T) {
	a, admin, _ := setup(t)
	user := core.M{"username": "Sara", "full_name": "سارا نمونه", "password": "secret2", "role_ids": []int{4}, "phone": "0912"}
	var made struct{ ID int64 }
	admin.Do("POST", "/api/users", user, 200, &made)
	wantError(t, admin.Do("POST", "/api/users", user, 400, nil), "قبلاً استفاده شده")
	path := "/api/users/" + strconv.FormatInt(made.ID, 10)

	sara := coretest.Login(t, a, "sara", "secret2")
	if me := get[core.M](sara, "/api/me"); me["must_change_password"] != true {
		t.Fatal("first password must be changed", me)
	}
	wantError(t, sara.Do("GET", "/api/users", nil, 403, nil), "گذرواژه")

	var sessions []core.M
	admin.Do("GET", "/api/sessions", nil, 200, &sessions)
	if len(sessions) != 2 {
		t.Fatal(sessions)
	}
	for _, s := range sessions {
		if s["username"] == "sara" {
			admin.Do("DELETE", "/api/sessions/"+strconv.Itoa(int(s["id"].(float64))), nil, 200, nil)
		} else if s["current"] != 1.0 {
			t.Fatal("own session not marked", s)
		}
	}
	sara.Do("GET", "/api/me", nil, 401, nil)

	sara = coretest.Login(t, a, "sara", "secret2")
	admin.Do("POST", path+"/password", core.M{"password": "secret3"}, 200, nil)
	sara.Do("GET", "/api/me", nil, 401, nil)
	sara = coretest.Login(t, a, "sara", "secret3")

	user["active"] = false
	admin.Do("PUT", path, user, 200, nil)
	sara.Do("GET", "/api/me", nil, 401, nil)
	sara.Do("POST", "/api/login", core.M{"username": "sara", "password": "secret3"}, 400, nil)

	// The administrator can neither lock the program nor himself out.
	me := core.M{"username": "admin", "full_name": "مدیر", "role_ids": []int{2}, "active": true}
	wantError(t, admin.Do("PUT", "/api/users/1", me, 400, nil), "از خودتان")
	me["role_ids"], me["active"] = []int{1}, false
	wantError(t, admin.Do("PUT", "/api/users/1", me, 400, nil), "خودتان")
	me["active"], me["branch_id"] = true, 1
	wantError(t, admin.Do("PUT", "/api/users/1", me, 400, nil), "تنها مدیر")
	delete(me, "branch_id")
	admin.Do("PUT", "/api/users/1", me, 200, nil)

	log := get[struct{ Rows []core.M }](admin, "/api/audit?entity=user&action=deactivate")
	if len(log.Rows) != 1 {
		t.Fatal(log)
	}
	d := get[core.M](admin, "/api/audit/"+strconv.Itoa(int(log.Rows[0]["id"].(float64))))
	if d["before"].(core.M)["active"] != 1.0 || d["after"].(core.M)["active"] != 0.0 {
		t.Fatal(d)
	}
}

func TestRolesAndEscalation(t *testing.T) {
	a, admin, _ := setup(t)
	var role struct{ ID int64 }
	admin.Do("POST", "/api/roles", core.M{"name": "سرپرست", "permissions": []string{"users.manage", "sales.view"}}, 200, &role)
	rolePath := "/api/roles/" + strconv.FormatInt(role.ID, 10)
	admin.Do("POST", "/api/users", core.M{"username": "lead", "full_name": "سرپرست", "password": "secret2", "role_ids": []int64{role.ID}}, 200, nil)
	lead := coretest.Login(t, a, "lead", "secret2")
	lead.Do("POST", "/api/me/password", core.M{"old": "secret2", "new": "secret4"}, 200, nil)

	// Someone who manages users but is not an administrator cannot become one.
	for _, r := range [][3]any{
		{"PUT", "/api/users/2", core.M{"username": "lead", "full_name": "سرپرست", "role_ids": []int64{role.ID, 1}}},
		{"POST", "/api/users", core.M{"username": "x", "full_name": "x", "password": "secret2", "role_ids": []int64{1}}},
		{"POST", "/api/users/1/password", core.M{"password": "stolen1"}},
		{"PUT", rolePath, core.M{"name": "سرپرست", "permissions": []string{"users.manage", "sales.view", "backup.manage"}}},
	} {
		wantError(t, lead.Do(r[0].(string), r[1].(string), r[2], 400, nil), "نمی‌توانید آن را به کسی بدهید")
	}
	wantError(t, admin.Do("PUT", "/api/roles/1", core.M{"name": "x", "permissions": []string{"sales.view"}}, 400, nil), "مدیر سیستم")
	wantError(t, admin.Do("DELETE", rolePath, nil, 400, nil), "1 کاربر")
	wantError(t, admin.Do("DELETE", "/api/roles/4", nil, 400, nil), "حذف نمی‌شوند")

	admin.Do("PUT", "/api/roles/4", core.M{"name": "فروشنده", "permissions": []string{"sales.view", "sales.create"}}, 200, nil)
	admin.Do("POST", "/api/roles", core.M{"name": "موقت", "permissions": []string{"sales.view"}}, 200, &role)
	admin.Do("DELETE", "/api/roles/"+strconv.FormatInt(role.ID, 10), nil, 200, nil)
	out := get[struct {
		Roles []struct {
			Key         *string
			Permissions []string
		}
		Permissions []core.M
	}](admin, "/api/roles")
	if len(out.Permissions) != len(core.Permissions) || len(out.Roles[3].Permissions) != 2 {
		t.Fatal(out)
	}
}

func TestSettings(t *testing.T) {
	a, admin, _ := setup(t)
	put := func(k, v string, status int) string {
		t.Helper()
		return admin.Do("PUT", "/api/settings", core.M{k: v}, status, nil)
	}
	put("shop_name", "تجهیزات نمونه", 200)
	for k, v := range map[string]string{"shop_name": " ", "tax_rate": "10001", "session_minutes": "2", "currency": "dollar", "date_format": "gregorian", "sms_url": "https://x",
		"sale_number_format": "A-1", "purchase_number_format": "{seq}{foo}", "logo_attachment_id": "7", "backup_dir": "/tmp", "update_token": "x", "setup_done": "0"} {
		put(k, v, 400)
	}
	put("costing_method", "fifo", 200)
	put("tax_rate", "۹۰۰", 200)

	preview := func(p string) core.M {
		return get[core.M](admin, "/api/settings/number-preview?doc=sale&pattern="+p)
	}
	for range 2 { // looking does not use the number up
		if p := preview("F{yy}-{seq:4}"); p["number"] != "F05-0001" {
			t.Fatal(p)
		}
	}
	if p := preview("{mm}{seq}"); p["error"] == nil {
		t.Fatal(p)
	}

	coretest.Must(t, a, func(c *core.Ctx) error {
		id, err := c.AddProduct("1", "کالا", 1000, 2000, nil)
		if err != nil {
			return err
		}
		return c.OpeningStock(id, 1, 5000, 5000, c.Today())
	})
	wantError(t, put("costing_method", "average", 400), "ثبت اولین ورود")
	put("costing_method", "fifo", 200)

	s := get[struct {
		Settings  map[string]string
		Locked    bool `json:"costing_locked"`
		Checklist []core.M
	}](admin, "/api/settings")
	if s.Settings["shop_name"] != "تجهیزات نمونه" || s.Settings["tax_rate"] != "900" || !s.Locked || len(s.Checklist) != 6 {
		t.Fatal(s)
	}
	if _, leaked := s.Settings["update_token"]; leaked {
		t.Fatal("token in answer")
	}

	// Places: the seeded warehouse holds stock and is the only one.
	w := core.M{"name": "انبار اصلی", "branch_id": 1, "active": false}
	wantError(t, admin.Do("PUT", "/api/settings/warehouses/1", w, 400, nil), "هنوز موجودی")
	admin.Do("POST", "/api/settings/branches", core.M{"name": "شعبهٔ دوم"}, 200, nil)
	admin.Do("POST", "/api/settings/warehouses", core.M{"name": "انبار دوم", "branch_id": 2}, 200, nil)
	wantError(t, admin.Do("PUT", "/api/settings/branches/2", core.M{"name": "شعبهٔ دوم", "active": false}, 400, nil), "انبار فعال")
	wantError(t, admin.Do("PUT", "/api/settings/warehouses/1", core.M{"name": "انبار اصلی", "branch_id": 2}, 400, nil), "گردش کالا")
	admin.Do("PUT", "/api/settings/warehouses/2", core.M{"name": "انبار دوم", "branch_id": 2, "active": false}, 200, nil)
	admin.Do("PUT", "/api/settings/branches/2", core.M{"name": "شعبهٔ دوم", "active": false}, 200, nil)
	wantError(t, admin.Do("PUT", "/api/settings/branches/1", core.M{"name": "مرکزی", "active": false}, 400, nil), "تنها شعبهٔ فعال")

	for _, k := range []string{"cash", "card", "transfer"} {
		admin.Do("PUT", "/api/settings/payment-methods/"+k, core.M{"active": false}, 200, nil)
	}
	admin.Do("PUT", "/api/settings/payment-methods/check", core.M{"active": false}, 400, nil)
}

func addCustomer(t *testing.T, a *core.App, name string) {
	coretest.Must(t, a, func(c *core.Ctx) error {
		id, err := c.AddParty("customer", name)
		c.Audit("create", "customer", id, name, nil, nil)
		return err
	})
}

func customers(t *testing.T, a *core.App) (n int64) {
	coretest.Must(t, a, func(c *core.Ctx) (err error) {
		n, err = c.Tx.Int("SELECT COUNT(*) FROM customers")
		return err
	})
	return n
}

func TestBackupAndRestore(t *testing.T) {
	a, admin, dir := setup(t)
	second := filepath.Join(t.TempDir(), "OneDrive")
	admin.Do("PUT", "/api/backup/settings", core.M{"backup_dir2": second, "update_token": "ghp_x"}, 200, nil)
	wantError(t, admin.Do("PUT", "/api/backup/settings", core.M{"backup_dir": second}, 400, nil), "فرق داشته باشد")
	wantError(t, admin.Do("PUT", "/api/backup/settings", core.M{"backup_dir2": "relative"}, 400, nil), "مسیر کامل")

	addCustomer(t, a, "پیش از پشتیبان")
	var info core.BackupInfo
	admin.Do("POST", "/api/backup", core.M{}, 200, &info)
	if filepath.Base(info.Path) != "TebYar-1405-10-05-1000.db" {
		t.Fatal(info)
	}
	type status struct {
		Files, Folders, Log []core.M
		Changed             bool
		TokenSet            bool `json:"token_set"`
	}
	raw := admin.Do("GET", "/api/backup", nil, 200, nil)
	var st status
	json.Unmarshal([]byte(raw), &st)
	if len(st.Files) != 2 || len(st.Folders) != 2 || st.Changed || !st.TokenSet || strings.Contains(raw, "ghp_x") {
		t.Fatal(raw)
	}

	addCustomer(t, a, "بعد از پشتیبان")
	check := func(path string) core.M {
		var m core.M
		admin.Do("POST", "/api/backup/check", core.M{"path": path}, 200, &m)
		return m
	}
	if m := check(info.Path); m["ok"] != true {
		t.Fatal(m)
	}

	// A damaged file is refused and nothing changes.
	good, err := os.ReadFile(info.Path)
	if err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, "TebYar-bad.db")
	damaged := bytes.Clone(good)
	copy(damaged[len(damaged)/2:], bytes.Repeat([]byte{0xAA}, 20000))
	os.WriteFile(bad, damaged, 0o600)
	if m := check(bad); m["ok"] != false {
		t.Fatal(m)
	}
	wantError(t, admin.Do("POST", "/api/backup/restore", core.M{"path": bad, "confirm": restoreWord}, 400, nil), "دست نخورده")
	wantError(t, admin.Do("POST", "/api/backup/restore", core.M{"path": info.Path, "confirm": "بله"}, 400, nil), restoreWord)
	admin.Do("POST", "/api/backup/restore", core.M{"path": a.Path, "confirm": restoreWord}, 400, nil)
	if n := customers(t, a); n != 2 {
		t.Fatal(n)
	}

	var res struct {
		SafetyCopy string `json:"safety_copy"`
	}
	admin.Do("POST", "/api/backup/restore", core.M{"path": info.Path, "confirm": restoreWord}, 200, &res)
	if n := customers(t, a); n != 1 {
		t.Fatal(n)
	}
	admin.Do("GET", "/api/me", nil, 401, nil)
	admin = coretest.Login(t, a, "admin", "secret1")
	after := get[status](admin, "/api/backup")
	if !after.TokenSet || len(after.Log) != 3 || after.Log[0]["kind"] != "before-restore" {
		t.Fatal(after)
	}
	// The safety copy brings the newer data back.
	admin.Do("POST", "/api/backup/restore", core.M{"path": res.SafetyCopy, "confirm": restoreWord}, 200, nil)
	if n := customers(t, a); n != 2 {
		t.Fatal(n)
	}
}

func TestAutoBackup(t *testing.T) {
	a, admin, dir := setup(t)
	now := a.Now()
	a.Now = func() time.Time { return now }
	count := func() int { e, _ := os.ReadDir(dir); return len(e) }
	run := func(kind string, want int) {
		t.Helper()
		if err := AutoBackup(a, kind); err != nil {
			t.Fatal(err)
		}
		if n := count(); n != want {
			t.Fatalf("%s: %d files, want %d", kind, n, want)
		}
	}
	run("start", 1)
	run("exit", 1) // nothing changed
	addCustomer(t, a, "یک")
	run("start", 1) // once a day
	run("exit", 2)
	run("exit", 2)
	coretest.Login(t, a, "admin", "secret1")
	now = now.AddDate(0, 0, 1)
	run("start", 2) // signing in is not a change

	admin = coretest.Login(t, a, "admin", "secret1")
	admin.Do("POST", "/api/backup", core.M{}, 200, nil) // the oldest manual one must survive
	manual := newBackupPath(dir, now)
	manual = strings.TrimSuffix(manual, "-2.db") + ".db"
	admin.Do("PUT", "/api/backup/settings", core.M{"backup_keep": "3"}, 200, nil)
	os.WriteFile(filepath.Join(dir, "TebYar-1404-01-01-1000.db"), []byte("someone's file"), 0o600)
	for i := range 6 {
		now = now.AddDate(0, 0, 1)
		addCustomer(t, a, strconv.Itoa(i))
		if err := AutoBackup(a, "exit"); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(); n != 5 { // 3 automatic, 1 manual, 1 unknown
		t.Fatal(n)
	}
	if _, err := os.Stat(manual); err != nil {
		t.Fatal(err)
	}

	admin = coretest.Login(t, a, "admin", "secret1") // days have passed
	admin.Do("PUT", "/api/backup/settings", core.M{"backup_auto": "0"}, 200, nil)
	run("exit", 5)
	admin.Do("PUT", "/api/backup/settings", core.M{"backup_auto": "1"}, 200, nil)
	os.RemoveAll(dir)
	os.WriteFile(dir, nil, 0o600) // the folder cannot be made
	if err := AutoBackup(a, "exit"); err == nil {
		t.Fatal("failure not reported")
	}
	st := get[struct{ Folders []core.M }](admin, "/api/backup")
	if st.Folders[0]["failed_at"] == "" || st.Folders[0]["message"] == "" {
		t.Fatal(st)
	}
}

func TestUpdate(t *testing.T) {
	a, admin, dir := setup(t)
	a.Version = "1.0.0"
	exe := []byte("MZ new program")
	content, token := exe, "secret-token"
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/latest") {
			sum := sha256.Sum256(exe)
			json.NewEncoder(w).Encode(core.M{"tag_name": "v1.2.0", "body": "تغییرات", "assets": []core.M{{"name": "TebYar.exe", "url": srv.URL + "/a", "size": len(exe), "digest": "sha256:" + hex.EncodeToString(sum[:])}}})
			return
		}
		w.Write(content)
	}))
	defer srv.Close()
	updateBaseURL, restartDelay = srv.URL, 0
	restarted, applied := make(chan bool, 1), ""
	Hooks.Restart = func() { restarted <- true }
	saved := applyUpdate
	applyUpdate = func(p string) error { applied = p; return nil }
	t.Cleanup(func() { updateBaseURL, applyUpdate, Hooks.Restart = "", saved, nil })

	wantError(t, admin.Do("POST", "/api/update/check", nil, 400, nil), "توکن")
	admin.Do("POST", "/api/update/download", nil, 400, nil)
	admin.Do("POST", "/api/update/apply", nil, 400, nil)
	admin.Do("PUT", "/api/backup/settings", core.M{"update_token": token}, 200, nil)
	settled := func() (p progress) {
		for range 200 {
			current.Lock()
			p = current.progress
			current.Unlock()
			if p.Phase != "downloading" {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		return p
	}
	a.Version = "0.0.0-dev"
	autoUpdate(a, true)
	if p := settled(); p.Release != nil {
		t.Fatal("a development build looked for a release")
	}
	a.Version = "1.0.0"
	for range 2 { // every opening looks and downloads, not only the first of the day
		current.progress = progress{}
		autoUpdate(a, true)
		if p := settled(); p.Release == nil || p.Error == "" { // the test file is no Windows program
			t.Fatal(p)
		}
	}
	current.progress = progress{}
	autoUpdate(a, false) // while it stays open, once a day is enough
	if p := settled(); p.Release != nil {
		t.Fatal(p)
	}
	coretest.Must(t, a, func(c *core.Ctx) error {
		if v := c.Setting("update_available"); v != "1.2.0" {
			t.Fatal(v)
		}
		return nil
	})
	admin.Do("POST", "/api/update/check", nil, 200, nil)

	type view struct {
		State struct {
			Phase, Error string
			Release      core.M
		}
	}
	// The tests run on another system, so only the refusal of a file that is no Windows program is real here;
	// package update tests the rest.
	admin.Do("POST", "/api/update/download", nil, 200, nil)
	var v view
	for range 100 {
		if v = get[view](admin, "/api/update"); v.State.Phase != "downloading" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if v.State.Phase != "idle" || !strings.Contains(v.State.Error, "ویندوز") || v.State.Release["version"] != "1.2.0" {
		t.Fatal(v)
	}

	current.Phase, current.file = "ready", "/x/new.exe"
	os.WriteFile(dir, nil, 0o600) // no backup possible: no update
	wantError(t, admin.Do("POST", "/api/update/apply", nil, 400, nil), "پشتیبان")
	if applied != "" {
		t.Fatal("installed without a backup")
	}
	os.Remove(dir)
	current.Phase, current.file = "ready", "/x/new.exe"
	admin.Do("POST", "/api/update/apply", nil, 200, nil)
	<-restarted
	if e, _ := os.ReadDir(dir); applied != "/x/new.exe" || len(e) != 1 {
		t.Fatal(applied, len(e))
	}
	if err := AutoBackup(a, "exit"); err != nil {
		t.Fatal(err)
	}
	if e, _ := os.ReadDir(dir); len(e) != 1 {
		t.Fatal("the exit backup ran again after the update backup")
	}

	current.progress = progress{}
	notExe := filepath.Join(t.TempDir(), "x.exe")
	os.WriteFile(notExe, []byte("hello"), 0o600)
	wantError(t, admin.Do("POST", "/api/update/file", core.M{"path": notExe}, 400, nil), "ویندوز")
}

func TestActivityAndHealth(t *testing.T) {
	a, admin, _ := setup(t)
	coretest.Must(t, a, func(c *core.Ctx) error {
		c.Audit("edit", "product", 9, "ویرایش کالای نیم‌فاصله", core.M{"purchase_price": 5, "sale_price": 7}, core.M{"purchase_price": 6, "sale_price": 8})
		id, err := c.Tx.Insert("roles", core.M{"name": "بازرس"})
		if err != nil {
			return err
		}
		if _, err := c.Tx.Insert("role_permissions", core.M{"role_id": id, "permission": "audit.view"}); err != nil {
			return err
		}
		_, err = c.CreateUser("viewer", "بازرس", "secret2", nil, []int64{id})
		return err
	})
	a.Log("error", "test", "boom")
	type list struct {
		Rows  []core.M
		Total int
	}
	viewer := coretest.Login(t, a, "viewer", "secret2")
	l := get[list](viewer, "/api/audit?q=%D9%86%DB%8C%D9%85+%D9%81%D8%A7%D8%B5%D9%84%D9%87&from=2026-12-26&to=2026-12-26")
	if l.Total != 1 {
		t.Fatal(l)
	}
	p := "/api/audit/" + strconv.Itoa(int(l.Rows[0]["id"].(float64)))
	if d := get[core.M](viewer, p); len(d["after"].(core.M)) != 1 {
		t.Fatal("cost shown", d)
	}
	if d := get[core.M](admin, p); len(d["after"].(core.M)) != 2 {
		t.Fatal(d)
	}
	if l := get[list](admin, "/api/audit?kind=session"); l.Total != 2 {
		t.Fatal(l)
	}
	if l := get[list](admin, "/api/audit?to=2026-12-25"); l.Total != 0 {
		t.Fatal(l)
	}
	if l := get[list](viewer, "/api/logs?level=error&q=boom"); l.Total != 1 {
		t.Fatal(l)
	}
	get[core.M](admin, "/api/audit/filters")
	viewer.Do("GET", "/api/data-health", nil, 403, nil)
	h := get[map[string]any](admin, "/api/data-health")
	for _, k := range []string{"books", "file", "links"} {
		if h[k].(core.M)["ok"] != true {
			t.Fatal(h)
		}
	}
}

// A branch may print its own name, code, logo and footer; a logo in use is never thrown away.
func TestBranchLetterhead(t *testing.T) {
	a, admin, _ := setup(t)
	logo := func(id int64) (n int64) {
		coretest.Must(t, a, func(c *core.Ctx) (err error) {
			if id == 0 {
				n, err = c.Tx.Insert("attachments", core.M{"owner_type": "logo", "owner_id": 1, "name": "l", "mime": "image/png", "size": 1, "data": []byte{0}, "created_at": "x"})
			} else {
				n, err = c.Tx.Int("SELECT COUNT(*) FROM attachments WHERE id=?", id)
			}
			return err
		})
		return n
	}
	first := logo(0)
	branch := core.M{"name": "شعبهٔ دو", "phone": "0214", "shop_name": " کلینیک ", "economic_code": "411", "print_footer": "سپاس", "logo_attachment_id": first}
	var made struct{ ID int64 }
	admin.Do("POST", "/api/settings/branches", branch, 200, &made)
	path := "/api/settings/branches/" + strconv.FormatInt(made.ID, 10)

	general := logo(0)
	admin.Do("PUT", "/api/settings", core.M{"logo_attachment_id": strconv.FormatInt(general, 10)}, 200, nil)
	if logo(first) != 1 {
		t.Fatal("changing the logo of the shop removed the logo of the branch")
	}
	second := logo(0)
	branch["logo_attachment_id"] = second
	admin.Do("PUT", path, branch, 200, nil)
	if logo(first) != 0 || logo(second) != 1 || logo(general) != 1 {
		t.Fatal("logos", logo(first), logo(second), logo(general))
	}
	heads := get[[]core.M](admin, "/api/lookups/letterheads")
	if h := heads[1]; len(heads) != 2 || h["shop_name"] != "کلینیک" || h["economic_code"] != "411" || h["print_footer"] != "سپاس" || h["phone"] != "0214" || h["logo_attachment_id"] != float64(second) {
		t.Fatal(heads)
	}
	if h := heads[0]; h["shop_name"] != "" || h["logo_attachment_id"] != nil {
		t.Fatal("a branch starts without its own identity", h)
	}
	for k, v := range map[string]any{"logo_attachment_id": 999, "shop_name": strings.Repeat("ن", 101), "economic_code": strings.Repeat("1", 51), "print_footer": strings.Repeat("ن", 501)} {
		bad := core.M{"name": "شعبهٔ دو", k: v}
		wantError(t, admin.Do("PUT", path, bad, 400, nil), "باید")
	}
	coretest.Must(t, a, func(c *core.Ctx) error { _, err := c.AddUser("two", "seller", &made.ID); return err })
	if own := get[[]core.M](coretest.Login(t, a, "two", "secret1"), "/api/lookups/letterheads"); len(own) != 1 || own[0]["id"] != float64(made.ID) {
		t.Fatal("a user of one branch sees", own)
	}
	delete(branch, "logo_attachment_id")
	admin.Do("PUT", path, branch, 200, nil)
	if logo(second) != 0 {
		t.Fatal("the removed logo was kept")
	}
}
