package main

import (
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// A freshly started profile window opens where Chrome last saw it, which can be the phone's
// second screen. These keep the first open on the primary display.

const (
	monDefPrimary     = 1
	monitorPrimary    = 1 // MONITORINFOF_PRIMARY
	swMaximize        = 3
	swpNoZOrderNoAct  = 0x0004 | 0x0010
	placeWatch        = 8 * time.Second // how long to wait for Chrome to show the window
	placeSettle       = 2 * time.Second // keep correcting after it appears (Chrome restores placement late)
	placePoll         = 150 * time.Millisecond
	restoreKeyDelay   = 300 * time.Millisecond // let the window take focus before keys go to it
	restoreWait       = 3 * time.Second
	vkControl         = 0x11
	vkShift           = 0x10
	vkT               = 0x54
	wmClose           = 0x0010
	th32csSnapProcess = 0x2
	invalidHandle     = ^uintptr(0)
)

var (
	procMonitorFromWindow   = user32.NewProc("MonitorFromWindow")
	procGetWindowRect       = user32.NewProc("GetWindowRect")
	procSetWindowPos        = user32.NewProc("SetWindowPos")
	procIsZoomed            = user32.NewProc("IsZoomed")
	procGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	procPostMessage         = user32.NewProc("PostMessageW")
	procCreateSnapshot      = kernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32First      = kernel32.NewProc("Process32FirstW")
	procProcess32Next       = kernel32.NewProc("Process32NextW")
	procCloseHandleP        = kernel32.NewProc("CloseHandle")
)

// placeNewWindow waits for the profile's first window, then keeps every window of it maximized
// on the primary display. When Chrome was already running, --restore-last-session is ignored,
// so the last session is brought back with Ctrl+Shift+T and the blank window it leaves is closed.
func placeNewWindow(dir string, restoreByKey bool) {
	deadline := time.Now().Add(placeWatch)
	var first uintptr
	for first == 0 && time.Now().Before(deadline) {
		if w := chromeWindows(dir); len(w) > 0 {
			first = w[0]
			break
		}
		time.Sleep(placePoll)
	}
	if first == 0 {
		return
	}
	fit := func() {
		for _, h := range chromeWindows(dir) {
			moveToPrimary(h)
			if z, _, _ := procIsZoomed.Call(h); z == 0 {
				procShowWindow.Call(h, swMaximize)
			}
		}
	}
	fit()
	if restoreByKey && reopenLastSession(dir, first) {
		fit()
	}
	for settle := time.Now().Add(placeSettle); time.Now().Before(settle); time.Sleep(placePoll) {
		fit() // Chrome may still apply its saved placement just after showing the window
	}
}

// reopenLastSession presses Ctrl+Shift+T in the new window; if that brings back a window, the
// blank one is closed. Keys are only sent when that window really has the keyboard.
func reopenLastSession(dir string, blank uintptr) bool {
	keybdEvent.Call(vkMenu, 0, 0, 0)
	keybdEvent.Call(vkMenu, 0, keyEventKeyUp, 0)
	procSetForegroundWindow.Call(blank)
	time.Sleep(restoreKeyDelay)
	if fg, _, _ := procGetForegroundWindow.Call(); fg != blank {
		return false
	}
	before := len(chromeWindows(dir))
	for _, k := range []uintptr{vkControl, vkShift, vkT} {
		keybdEvent.Call(k, 0, 0, 0)
	}
	for _, k := range []uintptr{vkT, vkShift, vkControl} {
		keybdEvent.Call(k, 0, keyEventKeyUp, 0)
	}
	for wait := time.Now().Add(restoreWait); time.Now().Before(wait); time.Sleep(placePoll) {
		if len(chromeWindows(dir)) > before {
			procPostMessage.Call(blank, wmClose, 0, 0)
			return true
		}
	}
	return true // tabs restored into the same window (or nothing to restore)
}

// chromeRunning reports whether chrome.exe is running (windows or not).
func chromeRunning() bool {
	snap, _, _ := procCreateSnapshot.Call(th32csSnapProcess, 0)
	if snap == invalidHandle {
		return false
	}
	defer procCloseHandleP.Call(snap)
	var pe processEntry
	pe.Size = uint32(unsafe.Sizeof(pe))
	for ok, _, _ := procProcess32First.Call(snap, uintptr(unsafe.Pointer(&pe))); ok != 0; ok, _, _ = procProcess32Next.Call(snap, uintptr(unsafe.Pointer(&pe))) {
		if strings.EqualFold(syscall.UTF16ToString(pe.ExeFile[:]), "chrome.exe") {
			return true
		}
	}
	return false
}

type processEntry struct {
	Size, Usage, PID  uint32
	DefaultHeapID     uintptr
	ModuleID, Threads uint32
	ParentPID         uint32
	PriClassBase      int32
	Flags             uint32
	ExeFile           [260]uint16
}

func monitorOf(mon uintptr) monitorInfo {
	mi := monitorInfo{}
	mi.Size = uint32(unsafe.Sizeof(mi))
	procGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
	return mi
}

// moveToPrimary keeps the window's size (shrunk to fit) and centres it in the primary work area.
func moveToPrimary(hwnd uintptr) {
	cur, _, _ := procMonitorFromWindow.Call(hwnd, monDefNearest)
	if monitorOf(cur).Flags&monitorPrimary != 0 {
		return
	}
	prim, _, _ := procMonitorFromPoint.Call(0, monDefPrimary)
	work := monitorOf(prim).Work
	zoomed, _, _ := procIsZoomed.Call(hwnd)
	if zoomed != 0 {
		procShowWindow.Call(hwnd, swRestore)
	}
	var r rect
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	w, h := min(r.R-r.L, work.R-work.L), min(r.B-r.T, work.B-work.T)
	x, y := work.L+(work.R-work.L-w)/2, work.T+(work.B-work.T-h)/2
	procSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), swpNoZOrderNoAct)
	if zoomed != 0 {
		procShowWindow.Call(hwnd, swMaximize)
	}
}
