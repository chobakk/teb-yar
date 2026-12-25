// Command tebyar is the طب یار desktop program: one exe that keeps its data in TebYar.db beside it.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"

	"tebyar/internal/admin"
	"tebyar/internal/core"
	"tebyar/internal/demo"
	"tebyar/internal/desktop"
	"tebyar/internal/modules"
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
		os.Exit(1)
	}
}

func run(dbPath string, port int, webDir string, useDemo bool) error {
	if dbPath == "" { // a custom database path is for development, where several copies may run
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
		return fmt.Errorf("برنامه اجرا نشد.\n%w", err)
	}
	defer a.Close()
	update.CleanupOld() // only now: until the database opens, the old program may still be needed
	a.Version = version
	admin.Hooks.PickFolder = desktop.PickFolder
	admin.Hooks.OpenPath = desktop.OpenPath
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
	err = desktop.Run("http://"+ln.Addr().String()+"/", appTitle, desktop.DataDir())
	srv.Close()
	if err != nil {
		return err
	}
	err = admin.AutoBackup(a, "exit") // does nothing when the data did not change since the backup before an update
	if restart.Load() {
		// The new version must find the database closed. It waits until this process lets go of the instance lock.
		return errors.Join(err, a.Close(), update.Restart())
	}
	return err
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
