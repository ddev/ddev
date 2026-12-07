package main

import (
	"syscall"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// user32, procFindWindowExW and procGetWindowThreadPID are in tray_windows.go.
var (
	procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procAttachThreadInput        = user32.NewProc("AttachThreadInput")
	procBringWindowToTop         = user32.NewProc("BringWindowToTop")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procOpenMutexW               = syscall.NewLazyDLL("kernel32.dll").NewProc("OpenMutexW")
	procGetCurrentThreadID       = syscall.NewLazyDLL("kernel32.dll").NewProc("GetCurrentThreadId")
)

// synchronize is the SYNCHRONIZE access right, enough to see that a mutex exists.
const synchronize = 0x00100000

// The names Wails gives the single-instance mutex and the message window
// that a second instance sends its arguments to.
func wailsInstanceNames() (mutex, class, window string) {
	id := "wails-app-" + appID
	return id + "-sim", id + "-sic", id + "-siw"
}

// handOffToRunningApp reports whether the app is already running. If it is,
// it lets that app take the foreground, which Windows otherwise refuses when
// the app shows its window for this launch: a process started through WSL2
// interop by `ddev gui` may set the foreground, but the running app may not.
// The caller then skips starting its own ddev gui, so Wails hands off at once.
func handOffToRunningApp() bool {
	mutexName, className, windowName := wailsInstanceNames()
	mutex, err := syscall.UTF16PtrFromString(mutexName)
	if err != nil {
		return false
	}
	h, _, _ := procOpenMutexW.Call(synchronize, 0, uintptr(unsafe.Pointer(mutex)))
	if h == 0 {
		return false
	}
	_ = syscall.CloseHandle(syscall.Handle(h))
	class, err := syscall.UTF16PtrFromString(className)
	if err != nil {
		return true
	}
	window, err := syscall.UTF16PtrFromString(windowName)
	if err != nil {
		return true
	}
	hwnd, _, _ := procFindWindowExW.Call(hwndMessage, 0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(window)))
	if hwnd != 0 {
		var pid uint32
		_, _, _ = procGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid != 0 {
			_, _, _ = procAllowSetForegroundWindow.Call(uintptr(pid))
		}
	}
	return true
}

// raiseWindow brings the window to the front when Focus left it behind.
// Focus is a bare SetForegroundWindow, which Windows refuses to an app the
// user isn't using; attached to the input of the window in front, it works.
func raiseWindow(w *application.WebviewWindow) {
	hwnd := uintptr(w.NativeWindow())
	if hwnd == 0 {
		return
	}
	fg, _, _ := procGetForegroundWindow.Call()
	if fg == hwnd {
		return
	}
	if fg != 0 {
		fgThread, _, _ := procGetWindowThreadPID.Call(fg, 0)
		self, _, _ := procGetCurrentThreadID.Call()
		if fgThread != 0 && fgThread != self {
			if ok, _, _ := procAttachThreadInput.Call(self, fgThread, 1); ok != 0 {
				defer func() { _, _, _ = procAttachThreadInput.Call(self, fgThread, 0) }()
			}
		}
	}
	_, _, _ = procBringWindowToTop.Call(hwnd)
	_, _, _ = procSetForegroundWindow.Call(hwnd)
}
