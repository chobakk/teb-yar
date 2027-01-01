package desktop

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	user32                       = windows.NewLazySystemDLL("user32.dll")
	procShowWindow               = user32.NewProc("ShowWindow")
	procIsIconic                 = user32.NewProc("IsIconic")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")
	procSendMessage              = user32.NewProc("SendMessageW")
	procLoadImage                = user32.NewProc("LoadImageW")
	procGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
	procGetDpiForSystem          = user32.NewProc("GetDpiForSystem")

	ole32                = windows.NewLazySystemDLL("ole32.dll")
	procCoCreateInstance = ole32.NewProc("CoCreateInstance")
)

// show brings the running program to the front; Run sets it for the kind of window in use.
var show atomic.Pointer[func()]

func setShow(f func()) { show.Store(&f) }

// OnShow sets what happens when the user starts the program again after its window has closed.
func OnShow(f func()) { setShow(f) }

// Run opens the program window on address and blocks until the user closes it.
func Run(address, title, dataDir string) error {
	if v, err := webviewloader.GetInstalledVersion(); err == nil && v != "" {
		if runWebView(address, title, dataDir) {
			return nil
		}
	}
	if exe := findBrowser(); exe != "" {
		if err := runBrowser(exe, address, dataDir); err == nil {
			return nil
		}
	}
	setShow(func() { shellOpen(address) })
	if err := shellOpen(address); err != nil {
		return fmt.Errorf("مرورگری برای نمایش برنامه پیدا نشد: %w", err)
	}
	done := make(chan struct{}, 2)
	setQuit(func() {
		select {
		case done <- struct{}{}:
		default: // already ending
		}
	})
	go func() {
		MessageBox(title, "برنامه در مرورگر شما باز شد.\n\nتا پایان کار این پنجره را نبندید؛ با بستن آن (دکمه OK) برنامه بسته می‌شود.")
		done <- struct{}{}
	}()
	<-done
	return nil
}

// externalLinks sends links to other sites to the default browser. Same-origin
// and blob: addresses keep the WebView2 defaults, so downloads and popups work.
const externalLinks = `(() => {
	const ext = u => {
		try { u = new URL(u, location.href) } catch { return false }
		if (u.origin === location.origin || !/^(https?|mailto|tel|sms):$/.test(u.protocol)) return false
		tebyarOpenExternal(u.href)
		return true
	}
	const onclick = e => {
		const a = e.composedPath().find(n => n.tagName === 'A' && n.href)
		if (a && !e.defaultPrevented && e.button !== 2 && ext(a.href)) e.preventDefault()
	}
	addEventListener('click', onclick)
	addEventListener('auxclick', onclick)
	const open = window.open
	window.open = (u, ...rest) => ext(u) ? null : open.call(window, u, ...rest)
})()`

// startLog ends the goroutine that owns thread when it logs; other goroutines log to next.
type startLog struct {
	thread uint32
	next   io.Writer
}

func (l startLog) Write(p []byte) (int, error) {
	if windows.GetCurrentThreadId() == l.thread {
		l.next.Write(p)
		runtime.Goexit()
	}
	return l.next.Write(p)
}

// roomy calls f with about 60 KB of free stack. Windows writes the record of a nil
// pointer fault, over 10 KB on new processors, on the goroutine's own stack. A stack
// that is still 8 KB overflows then, and Go ends the process instead of panicking.
//
//go:noinline
func roomy(f func()) {
	var room [64 << 10]byte // makes the stack 128 KB, and in use, so it does not shrink
	f()
	runtime.KeepAlive(&room)
}

// guarded calls start and then run on one thread of their own, because a window
// belongs to the thread that made it. It reports false when start failed, by
// runtime.Goexit or by log.Fatal: go-webview2 ends the whole process that way when
// the WebView2 runtime is broken, but its log line comes first and stops it here.
func guarded(start, run func()) bool {
	result := make(chan bool, 1)
	go func() {
		runtime.LockOSThread()
		ok := false
		defer func() { result <- ok }()
		func() {
			logTo := log.Writer()
			defer log.SetOutput(logTo)
			log.SetOutput(startLog{windows.GetCurrentThreadId(), logTo})
			// go-webview2 uses a nil pointer when the user closes the window before
			// WebView2 is ready. That is a normal end, not a failure.
			defer func() {
				if recover() != nil {
					ok = true
				}
			}()
			roomy(start)
		}()
		if !ok {
			run()
			ok = true
		}
	}()
	return <-result
}

// runWebView reports false when WebView2 could not start and a fallback is needed.
func runWebView(address, title, dataDir string) bool {
	var w webview2.WebView
	return guarded(func() {
		dpi, _, _ := procGetDpiForSystem.Call()
		w = webview2.NewWithOptions(webview2.WebViewOptions{
			DataPath:  filepath.Join(dataDir, "webview"),
			AutoFocus: true,
			WindowOptions: webview2.WindowOptions{
				Title:  title,
				Width:  uint(1280 * dpi / 96),
				Height: uint(800 * dpi / 96),
				IconId: 1,
				Center: true,
			},
		})
		if w == nil {
			runtime.Goexit()
		}
	}, func() {
		hwnd := uintptr(w.Window())
		setSmallIcon(hwnd)
		setShow(func() { raise(hwnd) })
		setQuit(w.Destroy) // posts WM_CLOSE, the same as the user closing the window
		w.Bind("tebyarOpenExternal", openExternal)
		w.Init(externalLinks)
		w.Navigate(address)
		procShowWindow.Call(hwnd, windows.SW_SHOWMAXIMIZED)
		procSetForegroundWindow.Call(hwnd)
		w.Run()
	})
}

// setSmallIcon loads the hand-made 16 px image; go-webview2 would scale the large one down.
func setSmallIcon(hwnd uintptr) {
	const imageIcon, smCXSmIcon, wmSetIcon, iconSmall = 1, 49, 0x80, 0
	var module windows.Handle
	windows.GetModuleHandleEx(0, nil, &module)
	size, _, _ := procGetSystemMetrics.Call(smCXSmIcon)
	if icon, _, _ := procLoadImage.Call(uintptr(module), 1, imageIcon, size, size, 0); icon != 0 {
		procSendMessage.Call(hwnd, wmSetIcon, iconSmall, icon)
	}
}

func openExternal(address string) error {
	u, err := url.Parse(address)
	if err != nil {
		return err
	}
	if !slices.Contains([]string{"http", "https", "mailto", "tel", "sms"}, u.Scheme) {
		return errors.New("این نوع پیوند باز نمی‌شود")
	}
	return shellOpen(u.String())
}

// findBrowser returns the path of Edge or Chrome, or "".
func findBrowser() string {
	for _, name := range []string{"msedge.exe", "chrome.exe"} {
		for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
			k, err := registry.OpenKey(root, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\`+name, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			path, _, err := k.GetStringValue("")
			k.Close()
			path = strings.Trim(path, `"`)
			if _, statErr := os.Stat(path); err == nil && statErr == nil {
				return path
			}
		}
	}
	return ""
}

// runBrowser shows address in an app window of a normal browser and waits for it.
func runBrowser(exe, address, dataDir string) error {
	cmd := exec.Command(exe, "--app="+address, "--user-data-dir="+filepath.Join(dataDir, "browser"),
		"--start-maximized", "--no-first-run", "--no-default-browser-check", "--disable-background-mode")
	if err := cmd.Start(); err != nil {
		return err
	}
	// Without the job a browser that outlives us would swallow the next start and make it return at once.
	if job, err := killOnCloseJob(); err == nil {
		defer windows.CloseHandle(job)
		if p, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid)); err == nil {
			windows.AssignProcessToJobObject(job, p)
			windows.CloseHandle(p)
		}
	}
	pid := uint32(cmd.Process.Pid)
	setShow(func() { raise(windowOf(pid)) })
	setQuit(func() { cmd.Process.Kill() })
	cmd.Wait() // the browser's exit code says nothing about our window
	return nil
}

// jobLimits is global because it is passed as a uintptr: a stack value could move.
var jobLimits = windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
	BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE},
}

func killOnCloseJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&jobLimits)), uint32(unsafe.Sizeof(jobLimits))); err != nil {
		windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

// windowSearch is filled by enumWindow, which is one callback because Windows callbacks are never freed.
type windowSearch struct {
	pid  uint32
	hwnd uintptr
}

var enumWindow = windows.NewCallback(func(hwnd windows.HWND, s *windowSearch) uintptr {
	var pid uint32
	windows.GetWindowThreadProcessId(hwnd, &pid)
	if pid == s.pid && windows.IsWindowVisible(hwnd) {
		s.hwnd = uintptr(hwnd)
		return 0
	}
	return 1
})

func windowOf(pid uint32) uintptr {
	s := windowSearch{pid: pid}
	windows.EnumWindows(enumWindow, unsafe.Pointer(&s))
	return s.hwnd
}

func raise(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	if min, _, _ := procIsIconic.Call(hwnd); min != 0 {
		procShowWindow.Call(hwnd, windows.SW_RESTORE)
	}
	procSetForegroundWindow.Call(hwnd)
}

// SingleInstance takes the lock called name. When another instance holds it,
// that instance's window comes to the front and first is false. A process that
// update.Restart started waits up to 30 seconds for the old one to exit.
func SingleInstance(name string) (release func(), first bool) {
	mutexName, err := windows.UTF16PtrFromString(`Local\` + name)
	if err != nil {
		return func() {}, true
	}
	eventName, _ := windows.UTF16PtrFromString(`Local\` + name + "-show")
	deadline := time.Now()
	if slices.Contains(os.Args[1:], afterUpdateFlag) {
		deadline = deadline.Add(30 * time.Second)
	}
	for {
		mutex, err := windows.CreateMutex(nil, false, mutexName)
		if err == nil {
			event, err := windows.CreateEvent(nil, 0, 0, eventName)
			if err == nil {
				go func() {
					for {
						if s, _ := windows.WaitForSingleObject(event, windows.INFINITE); s != windows.WAIT_OBJECT_0 {
							return
						}
						if f := show.Load(); f != nil {
							(*f)()
						}
					}
				}()
			}
			return func() { windows.CloseHandle(mutex) }, true
		}
		if mutex != 0 {
			windows.CloseHandle(mutex)
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if event, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, eventName); err == nil {
		const anyProcess = 0xFFFFFFFF
		procAllowSetForegroundWindow.Call(anyProcess)
		windows.SetEvent(event)
		windows.CloseHandle(event)
	}
	return func() {}, false
}

// MachineID is the id Windows gave this computer when it was installed; raw is empty when it cannot be read.
func MachineID() (kind, raw string) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Cryptography`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return "windows", ""
	}
	defer k.Close()
	v, _, _ := k.GetStringValue("MachineGuid")
	return "windows", strings.ToLower(strings.TrimSpace(v))
}

// OSName is Windows 11 or Windows 10; both call themselves version 10.
func OSName() string {
	if windows.RtlGetVersion().BuildNumber >= 22000 {
		return "Windows 11"
	}
	return "Windows 10"
}

// MessageBox shows text on top of every window and blocks until it is closed.
func MessageBox(title, text string) {
	const right, rtl = 0x80000, 0x100000
	t, _ := windows.UTF16PtrFromString(strings.ReplaceAll(title, "\x00", ""))
	m, _ := windows.UTF16PtrFromString(strings.ReplaceAll(text, "\x00", ""))
	windows.MessageBox(0, m, t, windows.MB_OK|windows.MB_ICONINFORMATION|windows.MB_SETFOREGROUND|windows.MB_TOPMOST|right|rtl)
}

// OpenPath opens a file or folder in the program Windows uses for it.
func OpenPath(path string) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	return shellOpen(path)
}

func shellOpen(target string) error {
	p, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, windows.StringToUTF16Ptr("open"), p, nil, nil, windows.SW_SHOWNORMAL)
}

func documentsDir() string {
	if p, err := windows.KnownFolderPath(windows.FOLDERID_Documents, windows.KF_FLAG_DEFAULT); err == nil {
		return p
	}
	return filepath.Join(os.Getenv("USERPROFILE"), "Documents")
}

var (
	clsidFileOpenDialog = windows.GUID{Data1: 0xDC1C5A9C, Data2: 0xE88A, Data3: 0x4DDE, Data4: [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidFileOpenDialog   = windows.GUID{Data1: 0xD57C7288, Data2: 0xD4AD, Data3: 0x4768, Data4: [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
)

// comObject is any COM interface pointer; methods are called by their vtable index.
type comObject struct{ vtbl *[32]uintptr }

// The directive keeps the pointers in args valid during the call.
//
//go:uintptrescapes
func (o *comObject) call(method int, args ...uintptr) error {
	hr, _, _ := syscall.SyscallN(o.vtbl[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	if int32(hr) < 0 {
		return windows.Errno(uint32(hr))
	}
	return nil
}

// PickFolder shows the Windows folder dialog. It returns "" when the user cancels.
func PickFolder(title string) (string, error) {
	// Method indexes from shobjidl_core.h.
	const release, dlgShow, setOptions, getOptions, setTitle, getResult = 2, 3, 9, 10, 17, 20
	const itemGetDisplayName, sigdnFileSysPath = 5, 0x80058000
	const pickFolders, forceFileSystem = 0x20, 0x40
	const cancelled = windows.Errno(0x800704C7)

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err == nil || err == syscall.Errno(windows.S_FALSE) {
		defer windows.CoUninitialize()
	}

	var dlg *comObject
	hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidFileOpenDialog)), 0, windows.CLSCTX_INPROC_SERVER,
		uintptr(unsafe.Pointer(&iidFileOpenDialog)), uintptr(unsafe.Pointer(&dlg)))
	if int32(hr) < 0 {
		return "", fmt.Errorf("پنجره انتخاب پوشه باز نشد: %w", windows.Errno(uint32(hr)))
	}
	defer dlg.call(release)

	var options uint32
	if err := dlg.call(getOptions, uintptr(unsafe.Pointer(&options))); err != nil {
		return "", err
	}
	if err := dlg.call(setOptions, uintptr(options|pickFolders|forceFileSystem)); err != nil {
		return "", err
	}
	if t, err := windows.UTF16PtrFromString(title); err == nil {
		dlg.call(setTitle, uintptr(unsafe.Pointer(t)))
	}
	// The user has just clicked in our window (or in the fallback browser's), so it is in front.
	if err := dlg.call(dlgShow, uintptr(windows.GetForegroundWindow())); err == cancelled {
		return "", nil
	} else if err != nil {
		return "", err
	}
	var item *comObject
	if err := dlg.call(getResult, uintptr(unsafe.Pointer(&item))); err != nil {
		return "", err
	}
	defer item.call(release)
	var name *uint16
	if err := item.call(itemGetDisplayName, sigdnFileSysPath, uintptr(unsafe.Pointer(&name))); err != nil {
		return "", err
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(name))
	return windows.UTF16PtrToString(name), nil
}
