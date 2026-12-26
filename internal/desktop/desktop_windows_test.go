package desktop

import (
	"io"
	"log"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestGuarded(t *testing.T) {
	log.SetOutput(io.Discard)
	// log.Fatal below a Windows callback, as in go-webview2.
	fatal := func() {
		windows.EnumWindows(windows.NewCallback(func(hwnd, param uintptr) uintptr {
			log.Fatal("broken runtime")
			return 0
		}), nil)
	}
	run := func() { t.Error("run was called after a failed start") }
	if guarded(fatal, run) {
		t.Error("log.Fatal counts as a success")
	}
	if !guarded(func() { var p *int; *p = 1 }, run) {
		t.Error("closing the window early counts as a failure")
	}
	log.Print("the logger still works")
	ran := false
	if !guarded(func() {}, func() { ran = true }) || !ran {
		t.Error("run was not called")
	}
}

func TestSingleInstance(t *testing.T) {
	shown := make(chan bool, 1)
	setShow(func() { shown <- true })
	release, first := SingleInstance("TebYar-test")
	if !first {
		t.Fatal("the first instance was refused")
	}
	if _, first := SingleInstance("TebYar-test"); first {
		t.Fatal("two instances")
	}
	select {
	case <-shown:
	case <-time.After(5 * time.Second):
		t.Error("the first window was not brought to the front")
	}
	release()
	release, first = SingleInstance("TebYar-test")
	if !first {
		t.Error("the lock was not released")
	}
	release()
}

func TestOpenExternalRefusesPrograms(t *testing.T) {
	for _, u := range []string{"file:///C:/Windows/System32/calc.exe", `C:\Windows\System32\calc.exe`, "ms-settings:", ""} {
		if openExternal(u) == nil {
			t.Errorf("opened %q", u)
		}
	}
}

func TestPrinters(t *testing.T) {
	names, err := Printers()
	if err != nil {
		t.Fatal(err)
	}
	t.Log(names)
	if err := OpenDrawer("no such printer"); err == nil {
		t.Error("a missing printer gives no error")
	}
}
