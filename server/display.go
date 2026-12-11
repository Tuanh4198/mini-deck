package main

import (
	"errors"
	"strings"
	"syscall"
	"unsafe"
)

// Attaching/detaching the virtual monitor to the desktop through the Windows display-config
// API: the same as "Extend these displays" / "Disconnect this display" in Settings, no admin.

var (
	procGetDisplayConfigBufferSizes = user32dll.NewProc("GetDisplayConfigBufferSizes")
	procQueryDisplayConfig          = user32dll.NewProc("QueryDisplayConfig")
	procSetDisplayConfig            = user32dll.NewProc("SetDisplayConfig")
	procDisplayConfigGetDeviceInfo  = user32dll.NewProc("DisplayConfigGetDeviceInfo")
)

const (
	qdcAllPaths        = 0x1
	qdcOnlyActivePaths = 0x2
	sdcTopologyExtend  = 0x4
	sdcUseSupplied     = 0x20
	sdcApply           = 0x80
	sdcSaveToDatabase  = 0x200
	sdcAllowChanges    = 0x400
	pathActive         = 0x1
	infoGetSourceName  = 1
	infoGetTargetName  = 2
	pathInfoSize       = 72
	modeInfoSize       = 64
	vddMonitorMark     = "MTT" // the driver's EDID manufacturer shows up in the monitor device path
)

type luid struct {
	Low  uint32
	High int32
}

type pathInfo struct {
	SrcAdapter luid
	SrcID      uint32
	SrcMode    uint32
	SrcFlags   uint32
	TgtAdapter luid
	TgtID      uint32
	TgtMode    uint32
	TgtTech    uint32
	TgtRot     uint32
	TgtScaling uint32
	TgtRefresh [2]uint32
	TgtScan    uint32
	TgtAvail   int32
	TgtFlags   uint32
	Flags      uint32
}

type modeInfo [modeInfoSize]byte

type targetName struct {
	Type, Size       uint32
	Adapter          luid
	ID               uint32
	Flags, Tech      uint32
	EdidMfg, EdidPrd uint16
	Connector        uint32
	Friendly         [64]uint16
	DevicePath       [128]uint16
}

type sourceName struct {
	Type, Size uint32
	Adapter    luid
	ID         uint32
	GDIName    [32]uint16
}

func queryPaths(flags uint32) ([]pathInfo, []modeInfo, error) {
	var np, nm uint32
	if rc, _, _ := procGetDisplayConfigBufferSizes.Call(uintptr(flags), uintptr(unsafe.Pointer(&np)),
		uintptr(unsafe.Pointer(&nm))); rc != 0 {
		return nil, nil, syscall.Errno(rc)
	}
	paths := make([]pathInfo, np+1)
	modes := make([]modeInfo, nm+1)
	if rc, _, _ := procQueryDisplayConfig.Call(uintptr(flags), uintptr(unsafe.Pointer(&np)), uintptr(unsafe.Pointer(&paths[0])),
		uintptr(unsafe.Pointer(&nm)), uintptr(unsafe.Pointer(&modes[0])), 0); rc != 0 {
		return nil, nil, syscall.Errno(rc)
	}
	return paths[:np], modes[:nm], nil
}

func isVirtualTarget(p pathInfo) bool {
	n := targetName{Type: infoGetTargetName, Size: uint32(unsafe.Sizeof(targetName{})), Adapter: p.TgtAdapter, ID: p.TgtID}
	if rc, _, _ := procDisplayConfigGetDeviceInfo.Call(uintptr(unsafe.Pointer(&n))); rc != 0 {
		return false
	}
	return strings.Contains(strings.ToUpper(syscall.UTF16ToString(n.DevicePath[:])), vddMonitorMark)
}

func gdiName(p pathInfo) string {
	n := sourceName{Type: infoGetSourceName, Size: uint32(unsafe.Sizeof(sourceName{})), Adapter: p.SrcAdapter, ID: p.SrcID}
	if rc, _, _ := procDisplayConfigGetDeviceInfo.Call(uintptr(unsafe.Pointer(&n))); rc != 0 {
		return ""
	}
	return syscall.UTF16ToString(n.GDIName[:])
}

// virtualDisplay returns the GDI name (e.g. \\.\DISPLAY3) when the virtual monitor is on the
// desktop, "" when it is detached.
func virtualDisplay() string {
	paths, _, err := queryPaths(qdcOnlyActivePaths)
	if err != nil {
		return ""
	}
	for _, p := range paths {
		if p.Flags&pathActive != 0 && isVirtualTarget(p) {
			return gdiName(p)
		}
	}
	return ""
}

func virtualInstalled() bool {
	paths, _, err := queryPaths(qdcAllPaths)
	if err != nil {
		return false
	}
	for _, p := range paths {
		if isVirtualTarget(p) {
			return true
		}
	}
	return false
}

// attachVirtual extends the desktop onto every connected display, which adds the virtual one.
func attachVirtual() error {
	if virtualDisplay() != "" {
		return nil
	}
	if !virtualInstalled() {
		return errors.New("chưa cài Virtual Display Driver")
	}
	if rc, _, _ := procSetDisplayConfig.Call(0, 0, 0, 0, sdcApply|sdcTopologyExtend); rc != 0 {
		return syscall.Errno(rc)
	}
	if virtualDisplay() == "" {
		return errors.New("Windows không gắn được màn hình ảo")
	}
	return nil
}

// detachVirtual drops only the virtual monitor's path; other displays keep their layout and
// windows on the virtual screen move back to the remaining ones.
func detachVirtual() error {
	paths, modes, err := queryPaths(qdcOnlyActivePaths)
	if err != nil {
		return err
	}
	keep := paths[:0]
	found := false
	for _, p := range paths {
		if isVirtualTarget(p) {
			found = true
			continue
		}
		keep = append(keep, p)
	}
	if !found {
		return nil
	}
	if len(keep) == 0 {
		return errors.New("không thể tắt màn hình duy nhất")
	}
	var mp uintptr
	if len(modes) > 0 {
		mp = uintptr(unsafe.Pointer(&modes[0]))
	}
	rc, _, _ := procSetDisplayConfig.Call(uintptr(len(keep)), uintptr(unsafe.Pointer(&keep[0])), uintptr(len(modes)), mp,
		sdcApply|sdcUseSupplied|sdcAllowChanges|sdcSaveToDatabase)
	if rc != 0 {
		return syscall.Errno(rc)
	}
	return nil
}
