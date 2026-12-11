package main

import (
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

// Chrome tags each window with its profile's taskbar id (AppUserModelID): "Chrome" for the
// Default profile, "Chrome.UserData.Profile61" for "Profile 61". That tells us whether a
// profile already has a window open, without guessing from titles.

const (
	chromeWindowClass  = "Chrome_WidgetWin_1"
	chromeTitleSuffix  = "Google Chrome"
	chromeDefaultAUMID = "Chrome"
	vtString           = 31 // VT_LPWSTR
	coinitApartment    = 0x2
)

var (
	shell32                      = syscall.NewLazyDLL("shell32.dll")
	ole32                        = syscall.NewLazyDLL("ole32.dll")
	procSHGetPropertyStoreForWnd = shell32.NewProc("SHGetPropertyStoreForWindow")
	procCoInitializeEx           = ole32.NewProc("CoInitializeEx")
	procCoUninitialize           = ole32.NewProc("CoUninitialize")
	procPropVariantClear         = ole32.NewProc("PropVariantClear")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	iidPropertyStore             = syscall.GUID{Data1: 0x886D8EEB, Data2: 0x8CF2, Data3: 0x4446, Data4: [8]byte{0x8D, 0x02, 0xCD, 0xBA, 0x1D, 0xBD, 0xCF, 0x99}}
	pkeyAppUserModelID           = propertyKey{fmtid: syscall.GUID{Data1: 0x9F4C2855, Data2: 0x9F79, Data3: 0x4B39, Data4: [8]byte{0xA8, 0xD0, 0xE1, 0xD4, 0x2D, 0xE1, 0xD5, 0xF3}}, pid: 5}
)

type propertyKey struct {
	fmtid syscall.GUID
	pid   uint32
}

type propVariant struct {
	vt        uint16
	_         [3]uint16
	val, val2 uintptr
}

// openChromeProfile brings the profile's window to the front if it is open; otherwise it starts
// the profile and restores the tabs it had last time.
func openChromeProfile(exe, dir string) error {
	if hwnd := findChromeWindow(dir); hwnd != 0 {
		if r, _, _ := procIsIconic.Call(hwnd); r != 0 {
			procShowWindow.Call(hwnd, swRestore)
		}
		keybdEvent.Call(vkMenu, 0, 0, 0)
		keybdEvent.Call(vkMenu, 0, keyEventKeyUp, 0)
		procSetForegroundWindow.Call(hwnd)
		return nil
	}
	keybdEvent.Call(vkMenu, 0, 0, 0)
	keybdEvent.Call(vkMenu, 0, keyEventKeyUp, 0)
	procAllowSetForeground.Call(asfwAny)
	running := chromeRunning() // a running Chrome ignores --restore-last-session for the new window
	if err := exec.Command(exe, "--profile-directory="+dir, "--restore-last-session").Start(); err != nil {
		return err
	}
	go placeNewWindow(dir, running) // maximized on the main screen, last tabs back
	return nil
}

func chromeAUMID(dir string) string {
	if dir == "Default" {
		return chromeDefaultAUMID
	}
	return chromeDefaultAUMID + ".UserData." + strings.ReplaceAll(dir, " ", "")
}

// findChromeWindow returns the front-most visible browser window of the profile, or 0.
func findChromeWindow(dir string) uintptr {
	if w := chromeWindows(dir); len(w) > 0 {
		return w[0]
	}
	return 0
}

// chromeWindows lists the profile's visible browser windows, front-most first.
func chromeWindows(dir string) []uintptr {
	runtime.LockOSThread() // COM is initialised per thread
	defer runtime.UnlockOSThread()
	procCoInitializeEx.Call(0, coinitApartment)
	defer procCoUninitialize.Call()

	want := chromeAUMID(dir)
	var found []uintptr
	enumWindows(func(hwnd uintptr) bool {
		if v, _, _ := procIsWindowVisible.Call(hwnd); v == 0 {
			return true
		}
		if windowString(procGetClassName, hwnd) != chromeWindowClass ||
			!strings.HasSuffix(windowString(procGetWindowText, hwnd), chromeTitleSuffix) {
			return true
		}
		if strings.EqualFold(windowAUMID(hwnd), want) {
			found = append(found, hwnd)
		}
		return true
	})
	return found
}

// windowAUMID reads System.AppUserModel.ID from the window's property store.
func windowAUMID(hwnd uintptr) string {
	var store uintptr
	if hr, _, _ := procSHGetPropertyStoreForWnd.Call(hwnd, uintptr(unsafe.Pointer(&iidPropertyStore)), uintptr(unsafe.Pointer(&store))); hr != 0 || store == 0 {
		return ""
	}
	vtbl := *(*[6]uintptr)(unsafe.Pointer(*(*uintptr)(unsafe.Pointer(store))))
	defer syscall.SyscallN(vtbl[2], store) // Release
	var pv propVariant
	if hr, _, _ := syscall.SyscallN(vtbl[5], store, uintptr(unsafe.Pointer(&pkeyAppUserModelID)), uintptr(unsafe.Pointer(&pv))); hr != 0 {
		return ""
	}
	defer procPropVariantClear.Call(uintptr(unsafe.Pointer(&pv)))
	if pv.vt != vtString || pv.val == 0 {
		return ""
	}
	var buf []uint16
	for p := pv.val; ; p += 2 { // NUL-terminated UTF-16 owned by the PROPVARIANT
		c := *(*uint16)(unsafe.Pointer(p))
		if c == 0 {
			break
		}
		buf = append(buf, c)
	}
	return syscall.UTF16ToString(buf)
}
