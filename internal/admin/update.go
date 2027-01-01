package admin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tebyar/internal/core"
	"tebyar/internal/update"
)

// Tests replace these.
var (
	updateBaseURL = ""
	applyUpdate   = update.Apply
	applyFromFile = update.ApplyFromFile
	restartDelay  = 700 * time.Millisecond // lets the answer reach the page before the window closes
)

// progress is where the update stands; the page polls it.
type progress struct {
	Phase   string          `json:"phase"` // idle, downloading, ready, installing
	Release *update.Release `json:"release"`
	Done    int64           `json:"done"`
	Total   int64           `json:"total"`
	Error   string          `json:"error"`
}

var current struct {
	sync.Mutex
	progress
	file   string
	cancel context.CancelFunc
}

func registerUpdate(a *core.App) {
	const perm = "backup.manage"
	a.Handle("GET /api/update", perm, func(c *core.Ctx) (any, error) {
		current.Lock()
		p := current.progress
		current.Unlock()
		return core.M{"version": c.App.Version, "state": p, "last_check": c.Setting("update_last_check")}, nil
	})
	a.HandleRaw("POST /api/update/check", perm, func(c *core.Ctx) (any, error) {
		rel, err := checkUpdate(c.R.Context(), c.App)
		if err != nil {
			return nil, updateError(c.App, err)
		}
		return core.M{"release": rel}, nil
	})
	a.HandleRaw("POST /api/update/download", perm, startDownload)
	a.HandleRaw("POST /api/update/cancel", perm, func(c *core.Ctx) (any, error) {
		current.Lock()
		defer current.Unlock()
		if current.cancel != nil {
			current.cancel()
		}
		return nil, nil
	})
	a.HandleRaw("POST /api/update/apply", perm, applyDownloaded)
	a.HandleRaw("POST /api/update/upload", perm, func(c *core.Ctx) (any, error) {
		path, err := receiveFile(c, ".exe")
		return core.M{"path": path}, err
	})
	a.HandleRaw("POST /api/update/file", perm, applyFile)
}

// updateError turns an error of package update, whose text is already meant for the user, into an answer.
func updateError(a *core.App, err error) error {
	if cause := errors.Unwrap(err); cause != nil {
		a.Log("warn", "update", cause.Error())
	}
	return core.Errf("%s.", strings.TrimSuffix(err.Error(), "."))
}

func client(a *core.App) (*update.Client, error) {
	u := &update.Client{Current: a.Version, BaseURL: updateBaseURL}
	err := a.Do(0, func(c *core.Ctx) error {
		u.Repo, u.Token = c.Setting("update_repo"), c.Setting("update_token")
		return nil
	})
	return u, err
}

func checkUpdate(ctx context.Context, a *core.App) (*update.Release, error) {
	u, err := client(a)
	if err != nil {
		return nil, err
	}
	rel, err := u.Check(ctx)
	if err != nil {
		return nil, err
	}
	current.Lock()
	if current.Phase == "" || current.Phase == "idle" {
		current.progress = progress{Phase: "idle", Release: rel}
	}
	current.Unlock()
	return rel, a.Do(0, func(c *core.Ctx) error {
		newer := ""
		if rel != nil {
			newer = rel.Version
		}
		return errors.Join(c.SetSetting("update_last_check", c.Stamp()), c.SetSetting("update_available", newer))
	})
}

func startDownload(c *core.Ctx) (any, error) { return nil, download(c.App) }

func download(a *core.App) error {
	u, err := client(a)
	if err != nil {
		return err
	}
	current.Lock()
	defer current.Unlock()
	if current.Phase == "downloading" || current.Phase == "installing" {
		return core.Errf("یک به‌روزرسانی در حال انجام است.")
	}
	rel := current.Release
	if rel == nil {
		return core.Errf("اول «بررسی نسخهٔ جدید» را بزنید.")
	}
	ctx, cancel := context.WithCancel(context.Background())
	current.cancel = cancel
	current.progress = progress{Phase: "downloading", Release: rel, Total: rel.Size}
	go func() {
		defer cancel()
		file, err := u.Download(ctx, rel, func(done, total int64) {
			current.Lock()
			current.Done, current.Total = done, total
			current.Unlock()
		})
		current.Lock()
		defer current.Unlock()
		current.cancel = nil
		current.Phase, current.file = "ready", file
		if err != nil {
			current.progress = progress{Phase: "idle", Release: rel}
			if ctx.Err() == nil {
				current.Error = updateError(a, err).Error()
			}
		}
	}()
	return nil
}

// install backs up, then runs apply; the program restarts when both succeeded.
func install(c *core.Ctx, what string, apply func() error) error {
	backupMu.Lock()
	defer backupMu.Unlock()
	f, err := appFolders(c.App)
	if err != nil {
		return err
	}
	if _, err := runBackup(c.App, "before-update", f.list()); err != nil {
		return core.Errf("نسخهٔ جدید نصب نشد، چون اول باید از اطلاعات پشتیبان گرفته شود و این کار انجام نشد. %s", err.Error())
	}
	if err := apply(); err != nil {
		return updateError(c.App, err)
	}
	if err := asUser(c, func(d *core.Ctx) error {
		d.Audit("update", "program", 0, "نصب "+what+" به‌جای نسخهٔ "+c.App.Version, nil, nil)
		return d.SetSetting("update_available", "")
	}); err != nil {
		c.App.Log("error", "update", err.Error())
	}
	time.AfterFunc(restartDelay, func() {
		if Hooks.Restart != nil {
			Hooks.Restart()
		}
	})
	return nil
}

func begin(phase string) (progress, string, error) {
	current.Lock()
	defer current.Unlock()
	switch {
	case current.Phase == "installing", current.Phase == "downloading" && phase == "":
		return progress{}, "", core.Errf("یک به‌روزرسانی در حال انجام است.")
	case phase == "ready" && current.Phase != "ready":
		return progress{}, "", core.Errf("هنوز نسخهٔ جدید دریافت نشده است.")
	}
	old := current.progress
	current.Phase = "installing"
	return old, current.file, nil
}

func applyDownloaded(c *core.Ctx) (any, error) {
	old, file, err := begin("ready")
	if err != nil {
		return nil, err
	}
	err = install(c, "نسخهٔ "+old.Release.Version, func() error { return applyUpdate(file) })
	if err != nil {
		if _, gone := os.Stat(file); gone != nil { // Apply removes a file it could not install
			old.Phase, file = "idle", ""
		}
		current.Lock()
		current.progress, current.file = old, file
		current.Unlock()
		return nil, err
	}
	return nil, nil
}

func applyFile(c *core.Ctx) (any, error) {
	var in struct{ Path string }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	in.Path = strings.Trim(strings.TrimSpace(in.Path), `"`)
	defer dropUpload(in.Path)
	if !filepath.IsAbs(in.Path) || !strings.EqualFold(filepath.Ext(in.Path), ".exe") {
		return nil, core.Errf("فایل TebYar.exe نسخهٔ جدید را انتخاب کنید یا مسیر کامل آن را بنویسید.")
	}
	if _, err := os.Stat(in.Path); err != nil {
		return nil, core.Errf("فایل «%s» پیدا نشد.", in.Path)
	}
	old, _, err := begin("")
	if err != nil {
		return nil, err
	}
	if err := install(c, "از فایل", func() error { return applyFromFile(in.Path) }); err != nil {
		current.Lock()
		current.progress = old
		current.Unlock()
		return nil, err
	}
	return nil, nil
}

// Background does the daily work while the program runs: the automatic backup and the search for a new version.
func Background(a *core.App) {
	dropAbandoned()
	for opening := true; ; opening = false {
		AutoBackup(a, "start")
		autoUpdate(a, opening)
		time.Sleep(time.Hour)
	}
}

// autoUpdate looks for a new version every time the program opens, and once a day while it stays open, and downloads
// it; update.InstallNext installs it at the next start. Without internet it stays silent and tries again an hour later.
func autoUpdate(a *core.App, opening bool) {
	if strings.HasPrefix(a.Version, "0.0.0") { // a development build must not replace itself with a release
		return
	}
	current.Lock()
	due := opening || current.Error != "" // the last download failed
	current.Unlock()
	if a.Do(0, func(c *core.Ctx) error {
		due = due || !strings.HasPrefix(c.Setting("update_last_check"), c.Today())
		return nil
	}) != nil || !due {
		return
	}
	if rel, err := checkUpdate(context.Background(), a); err != nil || rel == nil || rel.Version == update.Fetched() {
		return
	}
	current.Lock()
	idle := current.Phase == "idle"
	current.Unlock()
	if idle {
		_ = download(a) // the update page shows what went wrong
	}
}
