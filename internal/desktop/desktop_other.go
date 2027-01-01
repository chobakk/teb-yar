//go:build !windows

package desktop

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

// Run prints the address and blocks until the process is interrupted.
func Run(url, title, dataDir string) error {
	fmt.Println(title, url)
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(c)
	setQuit(func() {
		select {
		case c <- os.Interrupt:
		default: // already ending
		}
	})
	<-c
	return nil
}

// SingleInstance always reports the first instance outside Windows.
func SingleInstance(name string) (release func(), first bool) { return func() {}, true }

func OnShow(f func()) {}

func MachineID() (kind, raw string) {
	b, _ := os.ReadFile("/etc/machine-id")
	return "linux", strings.TrimSpace(string(b))
}

func OSName() string { return runtime.GOOS }

func MessageBox(title, text string) { fmt.Fprintf(os.Stderr, "%s: %s\n", title, text) }

func Printers() ([]string, error) { return nil, nil }

func OpenDrawer(printer string) error {
	return errors.New("کشوی پول فقط در ویندوز باز می‌شود")
}

func PickFolder(title string) (string, error) {
	return "", errors.New("انتخاب پوشه فقط در ویندوز ممکن است؛ مسیر را دستی وارد کنید")
}

func OpenPath(path string) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	return exec.Command("xdg-open", path).Start()
}

func documentsDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Documents")
}
