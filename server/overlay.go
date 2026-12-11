package main

import (
	"errors"
	"log"
	"runtime"
	"runtime/debug"
	"syscall"
	"time"
	"unsafe"
)

// A click-through, always-on-top transparent window covering the monitor under the mouse.
// Effects are drawn into a 32-bit premultiplied DIB and pushed with UpdateLayeredWindow.
// The window exists only while an effect is playing; idle costs nothing.

const (
	frameTime     = time.Second / 60
	fxQueueSize   = 8
	wsPopup       = 0x80000000
	wsExLayered   = 0x00080000
	wsExTransp    = 0x00000020
	wsExTopmost   = 0x00000008
	wsExToolWin   = 0x00000080
	wsExNoActive  = 0x08000000
	swHide        = 0
	swShowNoAct   = 4
	ulwAlpha      = 2
	monDefNearest = 2
	pmRemove      = 1
	dibRGB        = 0
)

var (
	gdi32                = syscall.NewLazyDLL("gdi32.dll")
	winmm                = syscall.NewLazyDLL("winmm.dll")
	procRegisterClassEx  = user32.NewProc("RegisterClassExW")
	procCreateWindowEx   = user32.NewProc("CreateWindowExW")
	procDefWindowProc    = user32.NewProc("DefWindowProcW")
	procUpdateLayered    = user32.NewProc("UpdateLayeredWindow")
	procGetCursorPos     = user32.NewProc("GetCursorPos")
	procMonitorFromPoint = user32.NewProc("MonitorFromPoint")
	procGetMonitorInfo   = user32.NewProc("GetMonitorInfoW")
	procGetDC            = user32.NewProc("GetDC")
	procPeekMessage      = user32.NewProc("PeekMessageW")
	procDispatchMessage  = user32.NewProc("DispatchMessageW")
	procSetDpiAwareness  = user32.NewProc("SetProcessDpiAwarenessContext")
	procCreateCompatDC   = gdi32.NewProc("CreateCompatibleDC")
	procCreateDIBSection = gdi32.NewProc("CreateDIBSection")
	procSelectObject     = gdi32.NewProc("SelectObject")
	procDeleteObject     = gdi32.NewProc("DeleteObject")
	procTimeBeginPeriod  = winmm.NewProc("timeBeginPeriod")
	procTimeEndPeriod    = winmm.NewProc("timeEndPeriod")
	fxQueue              = make(chan string, fxQueueSize)
	errUnknownEffect     = errors.New("unknown effect")
	errEffectQueueFull   = errors.New("effect queue full")
)

type point struct{ X, Y int32 }
type rect struct{ L, T, R, B int32 }

type monitorInfo struct {
	Size          uint32
	Monitor, Work rect
	Flags         uint32
}

type wndClassEx struct {
	Size, Style                uint32
	WndProc                    uintptr
	ClsExtra, WndExtra         int32
	Instance, Icon, Cursor, Bg uintptr
	MenuName, ClassName        *uint16
	IconSm                     uintptr
}

type bitmapInfo struct {
	Size                 uint32
	Width, Height        int32
	Planes, BitCount     uint16
	Compression, SizeImg uint32
	XPels, YPels         int32
	ClrUsed, ClrImp      uint32
	Colors               [1]uint32
}

// overlay owns the window and its back buffer; used only from its own locked OS thread.
type overlay struct {
	hwnd, memDC, bmp uintptr
	oldBmp           uintptr
	org              point
	cv               *canvas
	warned           bool
}

// playEffect queues a named effect; the overlay thread starts on first use.
func playEffect(name string) error {
	if _, ok := effectMakers[name]; !ok {
		return errUnknownEffect
	}
	select {
	case fxQueue <- name:
		return nil
	default:
		return errEffectQueueFull
	}
}

// initOverlay makes coordinates real pixels on high-DPI screens and starts the overlay thread.
func initOverlay() {
	procSetDpiAwareness.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	go overlayLoop()
}

func overlayLoop() {
	runtime.LockOSThread()
	ov, err := newOverlay()
	if err != nil {
		log.Printf("overlay: %v", err)
		return
	}
	var live []effect
	for {
		if len(live) == 0 {
			name := <-fxQueue
			if err := ov.fitMonitor(); err != nil {
				log.Printf("overlay: %v", err)
				continue
			}
			procTimeBeginPeriod.Call(1)
			live = append(live, effectMakers[name](ov.cv.w, ov.cv.h))
			procShowWindow.Call(ov.hwnd, swShowNoAct)
		}
		live = ov.runFrames(live)
		procShowWindow.Call(ov.hwnd, swHide)
		procTimeEndPeriod.Call(1)
		ov.release()
	}
}

// release gives the screen-sized buffer and decoded images back to Windows while idle.
func (ov *overlay) release() {
	procSelectObject.Call(ov.memDC, ov.oldBmp)
	procDeleteObject.Call(ov.bmp)
	ov.bmp, ov.cv = 0, nil
	dropSprites()
	debug.FreeOSMemory()
}

// runFrames plays until every effect has finished, accepting new ones meanwhile.
func (ov *overlay) runFrames(live []effect) []effect {
	last := time.Now()
	for len(live) > 0 {
		start := time.Now()
		dt := start.Sub(last).Seconds()
		last = start
		live = ov.acceptQueued(live)
		next := live[:0]
		clear(ov.cv.pix)
		for _, e := range live {
			if e.step(min(dt, 0.05)) {
				e.draw(ov.cv)
				next = append(next, e)
			}
		}
		live = next
		ov.present()
		pumpMessages()
		if wait := frameTime - time.Since(start); wait > 0 {
			time.Sleep(wait)
		}
	}
	return live
}

func (ov *overlay) acceptQueued(live []effect) []effect {
	for {
		select {
		case name := <-fxQueue:
			live = append(live, effectMakers[name](ov.cv.w, ov.cv.h))
		default:
			return live
		}
	}
}

func newOverlay() (*overlay, error) {
	cls, _ := syscall.UTF16PtrFromString("MiniDeckFx")
	wc := wndClassEx{
		WndProc:   syscall.NewCallback(func(h, m, w, l uintptr) uintptr { r, _, _ := procDefWindowProc.Call(h, m, w, l); return r }),
		ClassName: cls,
	}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, err := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return nil, err
	}
	hwnd, _, err := procCreateWindowEx.Call(wsExLayered|wsExTransp|wsExTopmost|wsExToolWin|wsExNoActive,
		uintptr(unsafe.Pointer(cls)), 0, wsPopup, 0, 0, 1, 1, 0, 0, 0, 0)
	if hwnd == 0 {
		return nil, err
	}
	screen, _, _ := procGetDC.Call(0)
	memDC, _, _ := procCreateCompatDC.Call(screen)
	return &overlay{hwnd: hwnd, memDC: memDC}, nil
}

// fitMonitor sizes the back buffer to the monitor under the cursor (kept while effects play).
func (ov *overlay) fitMonitor() error {
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	mon, _, _ := procMonitorFromPoint.Call(uintptr(*(*uint64)(unsafe.Pointer(&pt))), monDefNearest)
	mi := monitorInfo{}
	mi.Size = uint32(unsafe.Sizeof(mi))
	procGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
	w, h := int(mi.Monitor.R-mi.Monitor.L), int(mi.Monitor.B-mi.Monitor.T)
	ov.org = point{mi.Monitor.L, mi.Monitor.T}
	if ov.cv != nil && ov.cv.w == w && ov.cv.h == h {
		return nil
	}
	bi := bitmapInfo{Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32, Compression: dibRGB}
	bi.Size = 40
	var bits unsafe.Pointer
	bmp, _, err := procCreateDIBSection.Call(ov.memDC, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 {
		return err
	}
	old, _, _ := procSelectObject.Call(ov.memDC, bmp)
	if ov.bmp != 0 {
		procDeleteObject.Call(ov.bmp)
	} else {
		ov.oldBmp = old
	}
	ov.bmp = bmp
	ov.cv = &canvas{w: w, h: h, pix: unsafe.Slice((*byte)(bits), w*h*4)}
	return nil
}

func (ov *overlay) present() {
	size := point{int32(ov.cv.w), int32(ov.cv.h)}
	src := point{}
	blend := [4]byte{0, 0, 255, 1} // AC_SRC_OVER, 0, full opacity, AC_SRC_ALPHA
	if r, _, err := procUpdateLayered.Call(ov.hwnd, 0, uintptr(unsafe.Pointer(&ov.org)), uintptr(unsafe.Pointer(&size)),
		ov.memDC, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), ulwAlpha); r == 0 && !ov.warned {
		ov.warned = true
		log.Printf("overlay: UpdateLayeredWindow: %v", err)
	}
}

func pumpMessages() {
	var msg [64]byte
	for {
		if r, _, _ := procPeekMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, pmRemove); r == 0 {
			return
		}
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
	}
}
