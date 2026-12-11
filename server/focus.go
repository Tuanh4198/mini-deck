package main

import (
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	wtWindowClass = "CASCADIA_HOSTING_WINDOW_CLASS" // Windows Terminal top-level window
	vkMenu        = 0x12                            // Alt
	swRestore     = 9
	focusTimeout  = 4 * time.Second
	focusPoll     = 150 * time.Millisecond
)

var (
	user32                  = syscall.NewLazyDLL("user32.dll")
	procEnumWindows         = user32.NewProc("EnumWindows")
	procGetClassName        = user32.NewProc("GetClassNameW")
	procGetWindowText       = user32.NewProc("GetWindowTextW")
	procIsIconic            = user32.NewProc("IsIconic")
	procShowWindow          = user32.NewProc("ShowWindow")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procAllowSetForeground  = user32.NewProc("AllowSetForegroundWindow")
)

const asfwAny = ^uintptr(0) // ASFW_ANY: any process may take the foreground next

func windowString(proc *syscall.LazyProc, hwnd uintptr) string {
	buf := make([]uint16, 256)
	n, _, _ := proc.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf[:n])
}

// One callback for every EnumWindows walk: syscall.NewCallback slots are never freed and the
// runtime allows only about 2000, so a callback created per call would eventually panic.
var (
	enumMu    sync.Mutex
	enumVisit func(hwnd uintptr) bool
	enumCB    = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		if enumVisit(hwnd) {
			return 1
		}
		return 0
	})
)

// enumWindows calls visit for each top-level window until it returns false.
func enumWindows(visit func(hwnd uintptr) bool) {
	enumMu.Lock()
	defer enumMu.Unlock()
	enumVisit = visit
	procEnumWindows.Call(enumCB, 0)
	enumVisit = nil
}

// findTerminal returns the Windows Terminal window whose active tab is titled `title`.
func findTerminal(title string) uintptr {
	var found uintptr
	enumWindows(func(hwnd uintptr) bool {
		if windowString(procGetClassName, hwnd) == wtWindowClass && windowString(procGetWindowText, hwnd) == title {
			found = hwnd
			return false
		}
		return true
	})
	return found
}

// focusTerminal brings the new tab's window to the front so the keyboard (e.g. Ctrl+D) goes to it.
// Windows blocks background processes from taking focus; a synthetic Alt tap is the usual
// sanctioned workaround that makes SetForegroundWindow succeed.
func focusTerminal(title string) {
	deadline := time.Now().Add(focusTimeout)
	for time.Now().Before(deadline) {
		if hwnd := findTerminal(title); hwnd != 0 {
			if r, _, _ := procIsIconic.Call(hwnd); r != 0 {
				procShowWindow.Call(hwnd, swRestore)
			}
			keybdEvent.Call(vkMenu, 0, 0, 0)
			keybdEvent.Call(vkMenu, 0, keyEventKeyUp, 0)
			procSetForegroundWindow.Call(hwnd)
			return
		}
		time.Sleep(focusPoll)
	}
}
