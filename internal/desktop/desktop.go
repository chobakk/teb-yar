// Package desktop opens the program window and wraps the few native Windows
// features the program needs. Other systems get simple stand-ins for development.
package desktop

import (
	"os"
	"path/filepath"
	"sync/atomic"
)

// quit closes the window; Run sets it for the kind of window in use.
var quit atomic.Pointer[func()]

func setQuit(f func()) { quit.Store(&f) }

// Quit closes the program window, so that Run returns. It may be called from any goroutine.
func Quit() {
	if f := quit.Load(); f != nil {
		(*f)()
	}
}

// afterUpdateFlag is passed by update.Restart: the new process waits for the
// old one to let go of the instance lock instead of giving way to it.
const afterUpdateFlag = "--after-update"

// DataDir is where caches live (%LOCALAPPDATA%\TebYar), so nothing is written beside the exe.
func DataDir() string {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "TebYar")
}

// DefaultBackupDir is Documents\TebYar-Backup.
func DefaultBackupDir() string { return filepath.Join(documentsDir(), "TebYar-Backup") }
