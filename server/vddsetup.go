package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

// One-time, elevated: `deck-server.exe -install-vdd <MttVDD.inf>` creates the root device
// Root\MttVDD and installs the Virtual Display Driver on it (what `devcon install` does).
// Afterwards the deck only attaches/detaches the virtual monitor (no admin needed).

const vddHardwareID = `Root\MttVDD`

var (
	setupapi                     = syscall.NewLazyDLL("setupapi.dll")
	procSetupDiGetINFClass       = setupapi.NewProc("SetupDiGetINFClassW")
	procSetupDiCreateInfoList    = setupapi.NewProc("SetupDiCreateDeviceInfoList")
	procSetupDiCreateDeviceInfo  = setupapi.NewProc("SetupDiCreateDeviceInfoW")
	procSetupDiSetRegistryProp   = setupapi.NewProc("SetupDiSetDeviceRegistryPropertyW")
	procSetupDiCallClassInstall  = setupapi.NewProc("SetupDiCallClassInstaller")
	procSetupDiDestroyInfoList   = setupapi.NewProc("SetupDiDestroyDeviceInfoList")
	procUpdateDriverForPnPDevice = syscall.NewLazyDLL("newdev.dll").NewProc("UpdateDriverForPlugAndPlayDevicesW")
)

const (
	dicdGenerateID     = 1
	spdrpHardwareID    = 1
	difRegisterDevice  = 0x19
	installFlagForce   = 1
	invalidHandleValue = ^uintptr(0)
)

type spDevinfoData struct {
	CbSize    uint32
	ClassGUID syscall.GUID
	DevInst   uint32
	Reserved  uintptr
}

// runVDDSetup is the -install-vdd mode; the result goes to install.log beside the .inf.
func runVDDSetup(inf string) {
	err := installVDD(inf)
	msg := "ok"
	if err != nil {
		msg = "error: " + err.Error()
	}
	_ = os.WriteFile(filepath.Join(filepath.Dir(inf), "install.log"), []byte(msg+"\n"), 0o644)
	if err != nil {
		os.Exit(1)
	}
}

func installVDD(inf string) error {
	abs, err := filepath.Abs(inf)
	if err != nil {
		return err
	}
	infW, _ := syscall.UTF16PtrFromString(abs)
	var class syscall.GUID
	className := make([]uint16, 64)
	if ok, _, e := procSetupDiGetINFClass.Call(uintptr(unsafe.Pointer(infW)), uintptr(unsafe.Pointer(&class)),
		uintptr(unsafe.Pointer(&className[0])), uintptr(len(className)), 0); ok == 0 {
		return fmt.Errorf("đọc INF: %w", e)
	}
	set, _, e := procSetupDiCreateInfoList.Call(uintptr(unsafe.Pointer(&class)), 0)
	if set == invalidHandleValue {
		return fmt.Errorf("tạo danh sách thiết bị: %w", e)
	}
	defer procSetupDiDestroyInfoList.Call(set)
	data := spDevinfoData{CbSize: uint32(unsafe.Sizeof(spDevinfoData{}))}
	if ok, _, e := procSetupDiCreateDeviceInfo.Call(set, uintptr(unsafe.Pointer(&className[0])), uintptr(unsafe.Pointer(&class)),
		0, 0, dicdGenerateID, uintptr(unsafe.Pointer(&data))); ok == 0 {
		return fmt.Errorf("tạo thiết bị: %w", e)
	}
	hwid := append(utf16.Encode([]rune(vddHardwareID)), 0, 0) // REG_MULTI_SZ: double NUL
	if ok, _, e := procSetupDiSetRegistryProp.Call(set, uintptr(unsafe.Pointer(&data)), spdrpHardwareID,
		uintptr(unsafe.Pointer(&hwid[0])), uintptr(len(hwid)*2)); ok == 0 {
		return fmt.Errorf("gán hardware id: %w", e)
	}
	if ok, _, e := procSetupDiCallClassInstall.Call(difRegisterDevice, set, uintptr(unsafe.Pointer(&data))); ok == 0 {
		return fmt.Errorf("đăng ký thiết bị: %w", e)
	}
	idW, _ := syscall.UTF16PtrFromString(vddHardwareID)
	var reboot int32
	if ok, _, e := procUpdateDriverForPnPDevice.Call(0, uintptr(unsafe.Pointer(idW)), uintptr(unsafe.Pointer(infW)),
		installFlagForce, uintptr(unsafe.Pointer(&reboot))); ok == 0 {
		return fmt.Errorf("cài driver: %w", e)
	}
	if reboot != 0 {
		return errors.New("đã cài, Windows yêu cầu khởi động lại")
	}
	return nil
}
