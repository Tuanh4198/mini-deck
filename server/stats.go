package main

import (
	"net/http"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// Live PC numbers for the phone's "Máy tính" page. Nothing runs in the background: each /stats
// request reads a few cheap Win32 counters and compares them with the previous request.

var (
	kernel32              = syscall.NewLazyDLL("kernel32.dll")
	procGetSystemTimes    = kernel32.NewProc("GetSystemTimes")
	procGlobalMemStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
	procGetPowerStatus    = kernel32.NewProc("GetSystemPowerStatus")
	iphlpapi              = syscall.NewLazyDLL("iphlpapi.dll")
	procGetIfTable2       = iphlpapi.NewProc("GetIfTable2")
	procFreeMibTable      = iphlpapi.NewProc("FreeMibTable")
)

// MIB_IF_ROW2 layout (netioapi.h, x64): fixed size and the offsets of the fields read here.
const (
	ifRowSize        = 1352
	ifRowType        = 1128
	ifRowFlags       = 1152 // InterfaceAndOperStatusFlags, bit 0 = HardwareInterface
	ifRowOperStatus  = 1156
	ifRowInOctets    = 1208
	ifRowOutOctets   = 1280
	ifTypeLoopback   = 24
	ifOperStatusUp   = 1
	ifTableRowsStart = 8 // NumEntries (ULONG) padded to 8 before the rows
)

type sample struct {
	at                 time.Time
	idle, kernel, user uint64
	rx, tx             uint64
}

var (
	statsMu   sync.Mutex
	lastStats sample
)

type statsReply struct {
	CPU      int       `json:"cpu"` // %, -1 on the first request (no previous sample yet)
	RAMUsed  float64   `json:"ramUsed"`
	RAMTotal float64   `json:"ramTotal"` // GB
	Battery  int       `json:"battery"`  // %, -1 when the PC has no battery
	Charging bool      `json:"charging"`
	Down     float64   `json:"down"` // bytes/s, -1 on the first request
	Up       float64   `json:"up"`
	GPUs     []gpuStat `json:"gpus"` // discrete card first; null until the second request
}

func handleStats(w http.ResponseWriter, _ *http.Request) {
	now := readSample()
	statsMu.Lock()
	prev := lastStats
	lastStats = now
	statsMu.Unlock()

	r := statsReply{CPU: -1, Battery: -1, Down: -1, Up: -1}
	if !prev.at.IsZero() {
		total := (now.kernel - prev.kernel) + (now.user - prev.user) // kernel time includes idle
		if total > 0 {
			r.CPU = int(100 * (total - (now.idle - prev.idle)) / total)
		}
		if secs := now.at.Sub(prev.at).Seconds(); secs > 0 && now.rx >= prev.rx && now.tx >= prev.tx {
			r.Down = float64(now.rx-prev.rx) / secs
			r.Up = float64(now.tx-prev.tx) / secs
		}
	}
	r.RAMUsed, r.RAMTotal = memory()
	r.Battery, r.Charging = battery()
	r.GPUs = gpuStats()
	writeJSONResponse(w, r)
}

func readSample() sample {
	s := sample{at: time.Now()}
	var idle, kernel, user syscall.Filetime
	if ok, _, _ := procGetSystemTimes.Call(uintptr(unsafe.Pointer(&idle)),
		uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user))); ok != 0 {
		s.idle, s.kernel, s.user = ft(idle), ft(kernel), ft(user)
	}
	s.rx, s.tx = netBytes()
	return s
}

func ft(f syscall.Filetime) uint64 { return uint64(f.HighDateTime)<<32 | uint64(f.LowDateTime) }

func memory() (used, total float64) {
	var m struct {
		Length, MemoryLoad                        uint32
		TotalPhys, AvailPhys, TotalPageFile       uint64
		AvailPageFile, TotalVirtual, AvailVirtual uint64
		AvailExtendedVirtual                      uint64
	}
	m.Length = uint32(unsafe.Sizeof(m))
	if ok, _, _ := procGlobalMemStatusEx.Call(uintptr(unsafe.Pointer(&m))); ok == 0 {
		return 0, 0
	}
	const gb = 1 << 30
	return float64(m.TotalPhys-m.AvailPhys) / gb, float64(m.TotalPhys) / gb
}

func battery() (percent int, charging bool) {
	var p struct {
		ACLineStatus, BatteryFlag, BatteryLifePercent, SystemStatusFlag uint8
		BatteryLifeTime, BatteryFullLifeTime                            uint32
	}
	if ok, _, _ := procGetPowerStatus.Call(uintptr(unsafe.Pointer(&p))); ok == 0 {
		return -1, false
	}
	if p.BatteryFlag == 128 || p.BatteryFlag == 255 || p.BatteryLifePercent > 100 { // no battery / unknown
		return -1, false
	}
	return int(p.BatteryLifePercent), p.ACLineStatus == 1
}

// netBytes sums received/sent bytes over physical adapters that are up (skips loopback and the
// virtual filter layers that would count the same traffic twice).
func netBytes() (rx, tx uint64) {
	var table uintptr
	if rc, _, _ := procGetIfTable2.Call(uintptr(unsafe.Pointer(&table))); rc != 0 || table == 0 {
		return 0, 0
	}
	defer procFreeMibTable.Call(table)
	n := *(*uint32)(unsafe.Pointer(table))
	for i := uintptr(0); i < uintptr(n); i++ {
		row := table + ifTableRowsStart + i*ifRowSize
		at := func(off uintptr) unsafe.Pointer { return unsafe.Pointer(row + off) } //nolint:govet // OS-owned memory
		if *(*uint32)(at(ifRowType)) == ifTypeLoopback || *(*uint32)(at(ifRowOperStatus)) != ifOperStatusUp ||
			*(*uint8)(at(ifRowFlags))&1 == 0 {
			continue
		}
		rx += *(*uint64)(at(ifRowInOctets))
		tx += *(*uint64)(at(ifRowOutOctets))
	}
	return rx, tx
}
