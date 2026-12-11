package main

import (
	"sort"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

// GPU load per adapter, the way Task Manager shows it: PDH "GPU Engine" counters summed over
// processes per engine, then the busiest engine of each adapter. Adapters are named via DXGI.
// The PDH query is opened on the first /stats request and kept; it is only sampled per request.

var (
	pdh                      = syscall.NewLazyDLL("pdh.dll")
	procPdhOpenQuery         = pdh.NewProc("PdhOpenQueryW")
	procPdhAddEnglishCounter = pdh.NewProc("PdhAddEnglishCounterW")
	procPdhCollectQueryData  = pdh.NewProc("PdhCollectQueryData")
	procPdhGetFormattedArray = pdh.NewProc("PdhGetFormattedCounterArrayW")
	procCreateDXGIFactory1   = syscall.NewLazyDLL("dxgi.dll").NewProc("CreateDXGIFactory1")
	iidIDXGIFactory1         = syscall.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba, Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	gpuMu                    sync.Mutex
	gpuQuery, gpuCounter     uintptr
	gpuReady                 bool // first sample taken; rates need two
	gpuAdapters              []adapter
)

const (
	pdhMoreData     = 0x800007D2
	pdhFmtDouble    = 0x00000200
	pdhFmtNoCap100  = 0x00008000
	pdhItemSize     = 24 // PDH_FMT_COUNTERVALUE_ITEM_W on x64
	dxgiSoftware    = 2  // DXGI_ADAPTER_FLAG_SOFTWARE
	vtEnumAdapters1 = 12 // IDXGIFactory1
	vtGetDesc1      = 10 // IDXGIAdapter1
	vtRelease       = 2
)

type adapter struct {
	name string
	luid string // as it appears in PDH instance names: luid_0xHIGH_0xLOW
	vram uint64
}

type gpuStat struct {
	Name string `json:"name"`
	Pct  int    `json:"pct"` // -1 = adapter powered down (no engine instances)
}

// gpuStats returns nil until two samples exist.
func gpuStats() []gpuStat {
	gpuMu.Lock()
	defer gpuMu.Unlock()
	if gpuQuery == 0 {
		if !openGPUQuery() {
			return nil
		}
		gpuAdapters = listAdapters()
	}
	if rc, _, _ := procPdhCollectQueryData.Call(gpuQuery); rc != 0 {
		return nil
	}
	if !gpuReady {
		gpuReady = true
		return nil
	}
	engines := map[string]float64{} // "luid_..._eng_N" -> summed %
	for name, v := range readGPUCounters() {
		i := strings.Index(name, "luid_")
		j := strings.Index(name, "_engtype_")
		if i < 0 || j < i {
			continue
		}
		key := name[i:j] // luid_0x.._0x.._phys_0_eng_3
		key = key[:strings.Index(key, "_phys_")] + key[strings.LastIndex(key, "_eng_"):]
		engines[key] += v
	}
	out := make([]gpuStat, 0, len(gpuAdapters))
	for _, a := range gpuAdapters {
		pct, seen := 0.0, false
		for k, v := range engines {
			if strings.HasPrefix(k, a.luid+"_eng_") {
				seen = true
				if v > pct {
					pct = v
				}
			}
		}
		s := gpuStat{Name: a.name, Pct: -1}
		if seen {
			s.Pct = int(min(pct, 100) + 0.5)
		}
		out = append(out, s)
	}
	return out
}

func openGPUQuery() bool {
	path, _ := syscall.UTF16PtrFromString(`\GPU Engine(*)\Utilization Percentage`)
	if rc, _, _ := procPdhOpenQuery.Call(0, 0, uintptr(unsafe.Pointer(&gpuQuery))); rc != 0 {
		gpuQuery = 0
		return false
	}
	if rc, _, _ := procPdhAddEnglishCounter.Call(gpuQuery, uintptr(unsafe.Pointer(path)), 0,
		uintptr(unsafe.Pointer(&gpuCounter))); rc != 0 {
		return false
	}
	return true
}

func readGPUCounters() map[string]float64 {
	var size, count uint32
	rc, _, _ := procPdhGetFormattedArray.Call(gpuCounter, pdhFmtDouble|pdhFmtNoCap100,
		uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), 0)
	if rc != pdhMoreData || size == 0 {
		return nil
	}
	buf := make([]byte, size)
	if rc, _, _ = procPdhGetFormattedArray.Call(gpuCounter, pdhFmtDouble|pdhFmtNoCap100,
		uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&buf[0]))); rc != 0 {
		return nil
	}
	res := make(map[string]float64, count)
	for i := uint32(0); i < count; i++ {
		item := unsafe.Pointer(&buf[uintptr(i)*pdhItemSize])
		if *(*uint32)(unsafe.Add(item, 8)) > 1 { // CStatus: valid or new data only
			continue
		}
		name := syscall.UTF16ToString(unsafe.Slice(*(**uint16)(item), 512))
		res[name] = *(*float64)(unsafe.Add(item, 16))
	}
	return res
}

// listAdapters names each hardware GPU, biggest dedicated memory (the discrete card) first.
func listAdapters() []adapter {
	var factory uintptr
	if rc, _, _ := procCreateDXGIFactory1.Call(uintptr(unsafe.Pointer(&iidIDXGIFactory1)),
		uintptr(unsafe.Pointer(&factory))); rc != 0 {
		return nil
	}
	defer comCall(factory, vtRelease)
	var list []adapter
	for i := uintptr(0); ; i++ {
		var ad uintptr
		if rc := comCall(factory, vtEnumAdapters1, i, uintptr(unsafe.Pointer(&ad))); rc != 0 {
			break
		}
		var d struct {
			Description                  [128]uint16
			Vendor, Device, SubSys, Rev  uint32
			DedicatedVideo, DedicatedSys uintptr
			SharedSys                    uintptr
			LuidLow                      uint32
			LuidHigh                     int32
			Flags                        uint32
		}
		if comCall(ad, vtGetDesc1, uintptr(unsafe.Pointer(&d))) == 0 && d.Flags&dxgiSoftware == 0 {
			list = append(list, adapter{
				name: syscall.UTF16ToString(d.Description[:]),
				luid: "luid_0x" + hex8(uint32(d.LuidHigh)) + "_0x" + hex8(d.LuidLow),
				vram: uint64(d.DedicatedVideo),
			})
		}
		comCall(ad, vtRelease)
	}
	sort.SliceStable(list, func(a, b int) bool { return list[a].vram > list[b].vram })
	return list
}

//go:uintptrescapes
func comCall(obj uintptr, index int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(obj))                                     //nolint:govet // COM object
	fn := *(*uintptr)(unsafe.Pointer(vtbl + uintptr(index)*unsafe.Sizeof(vtbl))) //nolint:govet // COM vtable
	rc, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return rc
}

func hex8(v uint32) string {
	const digits = "0123456789ABCDEF"
	b := make([]byte, 8)
	for i := 7; i >= 0; i-- {
		b[i] = digits[v&0xF]
		v >>= 4
	}
	return string(b)
}
