// Command tebyar is the طب یار desktop program: one exe that keeps its data in TebYar.db beside it.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"tebyar/internal/admin"
	"tebyar/internal/core"
	"tebyar/internal/demo"
	"tebyar/internal/desktop"
	"tebyar/internal/modules"
	"tebyar/internal/report"
	"tebyar/internal/update"
	"tebyar/web"
)

var version = "0.0.0-dev"

const appTitle = "طب یار"

func main() {
	dbPath := flag.String("db", "", "database file (default: TebYar.db beside the program)")
	port := flag.Int("port", 47800, "local port")
	webDir := flag.String("web", "", "development: serve the interface from this folder")
	useDemo := flag.Bool("demo", false, "development: fill an empty database with two months of sample data (admin / secret1)")
	selftest := flag.Bool("selftest", false, "check the program with a temporary database and exit")
	flag.Bool("after-update", false, "started by the updater")
	flag.Parse()
	if *selftest {
		if err := runSelfTest(); err != nil {
			fmt.Fprintln(os.Stderr, "selftest failed:", err)
			os.Exit(1)
		}
		fmt.Println("selftest ok", version)
		return
	}
	if err := run(*dbPath, *port, *webDir, *useDemo); err != nil {
		desktop.MessageBox(appTitle, err.Error())
		if *dbPath == "" {
			fetchFix()
		}
		os.Exit(1)
	}
}

// fetchFix gets a newer version for a program that cannot open, so it cannot look for one on its update page either.
// update.InstallNext installs it at the next start.
func fetchFix() {
	if strings.HasPrefix(version, "0.0.0") { // a development build
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	c := &update.Client{Repo: core.DefaultSettings["update_repo"], Current: version}
	if rel, err := c.Check(ctx); err == nil && rel != nil {
		_, _ = c.Download(ctx, rel, nil)
	}
}

func run(dbPath string, port int, webDir string, useDemo bool) error {
	var notInstalled error // why the downloaded version is not running
	if dbPath == "" {      // a custom database path is for development, where several copies may run
		release, first := desktop.SingleInstance("TebYar")
		if !first {
			return nil
		}
		defer release()
	}
	if dbPath == "" {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		if insideTemp(exe) {
			return errors.New("برنامه از داخل فایل فشرده یا پوشهٔ موقت اجرا شده است و اطلاعات شما در آن پاک می‌شود.\n\nاول فایل TebYar.exe را در پوشه‌ای مثل D:\\TebYar کپی کنید و از همان‌جا اجرا کنید.")
		}
		started, err := update.InstallNext(version)
		if started {
			return nil
		}
		notInstalled = err
		dbPath = filepath.Join(filepath.Dir(exe), "TebYar.db")
	}
	a, err := core.OpenWith(dbPath, func(path string) error {
		dir := desktop.DefaultBackupDir()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		return copyOnce(path, filepath.Join(dir, "TebYar-before-"+version+".db"))
	})
	if err != nil {
		if dir := filepath.Dir(dbPath); !writable(dir) {
			return fmt.Errorf("برنامه اجازهٔ نوشتن در پوشهٔ «%s» را ندارد.\n\nپوشهٔ برنامه را با همهٔ فایل‌هایش به جایی مثل D:\\TebYar یا Documents ببرید و دوباره اجرا کنید.", dir)
		}
		return fmt.Errorf("برنامه اجرا نشد.\n%w", err)
	}
	defer a.Close()
	update.CleanupOld() // only now: until the database opens, the old program may still be needed
	a.Version = version
	if notInstalled != nil {
		a.Log("warn", "update", errors.Join(notInstalled, errors.Unwrap(notInstalled)).Error())
	}
	admin.Hooks.PickFolder = desktop.PickFolder
	admin.Hooks.OpenPath = desktop.OpenPath
	admin.Hooks.Printers = desktop.Printers
	a.OpenDrawer = desktop.OpenDrawer
	admin.Hooks.DefaultBackupDir = desktop.DefaultBackupDir
	var restart atomic.Bool
	admin.Hooks.Quit = desktop.Quit
	admin.Hooks.Restart = func() { restart.Store(true); desktop.Quit() }
	modules.RegisterAll(a)
	if useDemo {
		if err := demo.Full(a); err != nil {
			return err
		}
	}
	var files fs.FS = web.Files
	if webDir != "" {
		files = os.DirFS(webDir)
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		if ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return err
		}
	}
	srv := &http.Server{Handler: a.Server(http.FileServerFS(files))}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			a.Log("error", "server", err.Error())
		}
	}()
	go admin.Background(a)
	report.Start(desktop.DataDir())
	err = desktop.Run("http://"+ln.Addr().String()+"/", appTitle, desktop.DataDir())
	srv.Close()
	if err != nil {
		return err
	}
	desktop.OnShow(func() { restart.Store(true) }) // started again while the last backup is being written
	err = admin.AutoBackup(a, "exit")              // does nothing when the data did not change since the backup before an update
	if restart.Load() {
		// The new version must find the database closed. It waits until this process lets go of the instance lock.
		return errors.Join(err, a.Close(), update.Restart())
	}
	return err
}

// insideTemp reports a program started from inside a ZIP file: Windows unpacks it to the temporary folder and cleans that up later.
func insideTemp(exe string) bool {
	long := func(p string) string { // TEMP may hold a short name such as ALI~1
		if q, err := filepath.EvalSymlinks(p); err == nil {
			p = q
		}
		return strings.ToLower(filepath.Clean(p))
	}
	return strings.HasPrefix(long(exe), long(os.TempDir())+string(filepath.Separator))
}

func writable(dir string) bool {
	f, err := os.CreateTemp(dir, "TebYar-*.tmp")
	if err != nil {
		return false
	}
	f.Close()
	return os.Remove(f.Name()) == nil
}

func copyOnce(src, dst string) error {
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	tmp := dst + ".tmp" // a half-written copy must not pass for a backup
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func runSelfTest() error {
	dir, err := os.MkdirTemp("", "tebyar")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	core.HashIterations = 1000
	a, err := core.Open(filepath.Join(dir, "TebYar.db"))
	if err != nil {
		return err
	}
	defer a.Close()
	modules.RegisterAll(a)
	if err := demo.Full(a); err != nil {
		return err
	}
	if _, err := a.BackupTo(filepath.Join(dir, "backup.db")); err != nil {
		return err
	}
	if err := a.RestoreFrom(filepath.Join(dir, "backup.db"), filepath.Join(dir, "safety.db")); err != nil {
		return err
	}
	return a.Do(0, func(c *core.Ctx) error { return c.CheckBooks() })
}
