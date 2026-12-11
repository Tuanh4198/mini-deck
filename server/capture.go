package main

import (
	"errors"
	"syscall"
	"unsafe"
)

// Grabs the virtual monitor's image with DXGI Desktop Duplication. Windows only hands out a new
// frame when something on that screen changed, so a still screen costs nothing.

var (
	procD3D11CreateDevice = syscall.NewLazyDLL("d3d11.dll").NewProc("D3D11CreateDevice")
	iidIDXGIOutput1       = syscall.GUID{Data1: 0x00cddea8, Data2: 0x939b, Data3: 0x4b83, Data4: [8]byte{0xa3, 0x40, 0xa6, 0x85, 0x22, 0x66, 0x66, 0xcc}}
	iidID3D11Texture2D    = syscall.GUID{Data1: 0x6f15aaf2, Data2: 0xd208, Data3: 0x4e89, Data4: [8]byte{0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}}
	errAccessLost         = errors.New("desktop duplication lost")
)

const (
	vtQueryInterface   = 0
	vtEnumOutputs      = 7  // IDXGIAdapter1
	vtOutputGetDesc    = 7  // IDXGIOutput
	vtDuplicateOutput  = 22 // IDXGIOutput1
	vtDuplGetDesc      = 7  // IDXGIOutputDuplication
	vtAcquireNextFrame = 8
	vtReleaseFrame     = 14
	vtCreateTexture2D  = 5  // ID3D11Device
	vtMap              = 14 // ID3D11DeviceContext
	vtUnmap            = 15
	vtCopyResource     = 47
	d3dSDKVersion      = 7
	dxgiFormatBGRA     = 87
	usageStaging       = 3
	cpuAccessRead      = 0x20000
	mapRead            = 1
	hrWaitTimeout      = 0x887A0027
	hrAccessLost       = 0x887A0026
	hrInvalidCall      = 0x887A0001
)

type outputDesc struct {
	DeviceName [32]uint16
	Rect       [4]int32
	Attached   int32
	Rotation   uint32
	Monitor    uintptr
}

type duplDesc struct {
	Width, Height     uint32
	RefreshNum, Den   uint32
	Format, Scanline  uint32
	Scaling, Rotation uint32
	InSystemMemory    int32
}

type frameInfo struct {
	LastPresentTime, LastMouseUpdateTime int64
	AccumulatedFrames                    uint32
	RectsCoalesced, ProtectedMasked      int32
	PointerX, PointerY                   int32
	PointerVisible                       int32
	TotalMetadata, PointerShapeSize      uint32
}

type texDesc struct {
	Width, Height, MipLevels, ArraySize, Format uint32
	SampleCount, SampleQuality                  uint32
	Usage, Bind, CPUAccess, Misc                uint32
}

type mapped struct {
	Data       uintptr
	RowPitch   uint32
	DepthPitch uint32
}

type capturer struct {
	dev, ctx, dup, staging uintptr
	w, h                   int
	originX, originY       int // the monitor's top-left on the desktop
	ptrX, ptrY             int
	ptrVisible             bool
}

// newCapturer opens the output whose GDI name is gdi (the virtual monitor) on its own adapter.
func newCapturer(gdi string) (*capturer, error) {
	var factory uintptr
	if rc, _, _ := procCreateDXGIFactory1.Call(uintptr(unsafe.Pointer(&iidIDXGIFactory1)), uintptr(unsafe.Pointer(&factory))); rc != 0 {
		return nil, syscall.Errno(rc)
	}
	defer comCall(factory, vtRelease)
	for i := uintptr(0); ; i++ {
		var ad uintptr
		if comCall(factory, vtEnumAdapters1, i, uintptr(unsafe.Pointer(&ad))) != 0 {
			return nil, errors.New("không thấy màn hình ảo trong DXGI")
		}
		c, err := openOnAdapter(ad, gdi)
		comCall(ad, vtRelease)
		if c != nil || err != nil {
			return c, err
		}
	}
}

func openOnAdapter(ad uintptr, gdi string) (*capturer, error) {
	for j := uintptr(0); ; j++ {
		var out uintptr
		if comCall(ad, vtEnumOutputs, j, uintptr(unsafe.Pointer(&out))) != 0 {
			return nil, nil
		}
		var d outputDesc
		comCall(out, vtOutputGetDesc, uintptr(unsafe.Pointer(&d)))
		if syscall.UTF16ToString(d.DeviceName[:]) != gdi {
			comCall(out, vtRelease)
			continue
		}
		c, err := duplicate(ad, out)
		comCall(out, vtRelease)
		if c != nil {
			c.originX, c.originY = int(d.Rect[0]), int(d.Rect[1])
		}
		return c, err
	}
}

func duplicate(ad, out uintptr) (*capturer, error) {
	c := &capturer{}
	if rc, _, _ := procD3D11CreateDevice.Call(ad, 0, 0, 0, 0, 0, d3dSDKVersion,
		uintptr(unsafe.Pointer(&c.dev)), 0, uintptr(unsafe.Pointer(&c.ctx))); rc != 0 {
		return nil, syscall.Errno(rc)
	}
	var out1 uintptr
	if comCall(out, vtQueryInterface, uintptr(unsafe.Pointer(&iidIDXGIOutput1)), uintptr(unsafe.Pointer(&out1))) != 0 {
		c.close()
		return nil, errors.New("IDXGIOutput1 không có")
	}
	rc := comCall(out1, vtDuplicateOutput, c.dev, uintptr(unsafe.Pointer(&c.dup)))
	comCall(out1, vtRelease)
	if rc != 0 {
		c.close()
		return nil, syscall.Errno(rc)
	}
	var dd duplDesc
	comCall(c.dup, vtDuplGetDesc, uintptr(unsafe.Pointer(&dd)))
	c.w, c.h = int(dd.Width)&^1, int(dd.Height)&^1
	td := texDesc{Width: dd.Width, Height: dd.Height, MipLevels: 1, ArraySize: 1, Format: dxgiFormatBGRA,
		SampleCount: 1, Usage: usageStaging, CPUAccess: cpuAccessRead}
	if comCall(c.dev, vtCreateTexture2D, uintptr(unsafe.Pointer(&td)), 0, uintptr(unsafe.Pointer(&c.staging))) != 0 {
		c.close()
		return nil, errors.New("không tạo được vùng đệm ảnh")
	}
	return c, nil
}

// next waits up to timeoutMs for a change. image=true when the screen content changed (staging
// holds it); moved=true when only the pointer moved. errAccessLost: mode change, lock screen…
func (c *capturer) next(timeoutMs uint32) (image, moved bool, err error) {
	var info frameInfo
	var res uintptr
	rc := uint32(comCall(c.dup, vtAcquireNextFrame, uintptr(timeoutMs), uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&res))))
	switch {
	case rc == hrWaitTimeout:
		return false, false, nil
	case rc == hrAccessLost || rc == hrInvalidCall:
		return false, false, errAccessLost
	case rc != 0:
		return false, false, syscall.Errno(rc)
	}
	defer comCall(c.dup, vtReleaseFrame)
	defer comCall(res, vtRelease)
	if info.LastPresentTime == 0 {
		return false, moved, nil
	}
	var tex uintptr
	if comCall(res, vtQueryInterface, uintptr(unsafe.Pointer(&iidID3D11Texture2D)), uintptr(unsafe.Pointer(&tex))) != 0 {
		return false, moved, nil
	}
	comCall(c.ctx, vtCopyResource, c.staging, tex)
	comCall(tex, vtRelease)
	return true, moved, nil
}

var procGetCursorInfo = user32dll.NewProc("GetCursorInfo")

// pollPointer reads the mouse position: the virtual monitor uses a hardware cursor, so Desktop
// Duplication does not report it. Returns true when it moved on/off or across this screen.
func (c *capturer) pollPointer() bool {
	var ci struct {
		Size, Flags uint32
		Cursor      uintptr
		X, Y        int32
	}
	ci.Size = uint32(unsafe.Sizeof(ci))
	if ok, _, _ := procGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci))); ok == 0 {
		return false
	}
	x, y := int(ci.X)-c.originX, int(ci.Y)-c.originY
	vis := ci.Flags&1 != 0 && x >= 0 && y >= 0 && x < c.w && y < c.h
	if vis == c.ptrVisible && (!vis || (x == c.ptrX && y == c.ptrY)) {
		return false
	}
	c.ptrX, c.ptrY, c.ptrVisible = x, y, vis
	return true
}

// read maps the last captured image (BGRA) for fn.
func (c *capturer) read(fn func(pix []byte, pitch int)) error {
	var m mapped
	if comCall(c.ctx, vtMap, c.staging, 0, mapRead, 0, uintptr(unsafe.Pointer(&m))) != 0 {
		return errors.New("không đọc được ảnh")
	}
	defer comCall(c.ctx, vtUnmap, c.staging, 0)
	fn(unsafe.Slice((*byte)(unsafe.Pointer(m.Data)), int(m.RowPitch)*c.h), int(m.RowPitch)) //nolint:govet // GPU-mapped memory
	return nil
}

func (c *capturer) close() {
	for _, p := range []uintptr{c.staging, c.dup, c.ctx, c.dev} {
		if p != 0 {
			comCall(p, vtRelease)
		}
	}
	*c = capturer{}
}
