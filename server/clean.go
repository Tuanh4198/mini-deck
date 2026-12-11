package main

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// "Dọn nhanh": only things that cannot lose work.
//   - close apps Windows itself marks "Not Responding" (already frozen; checked again at run time)
//   - delete files older than a day from the user's Temp folder (files in use are skipped)
//   - flush the DNS cache
// GET /clean previews what would happen; POST /clean does it. RAM is never force-trimmed: that
// only makes apps reload from disk and feels slower.

const tempMinAge = 24 * time.Hour

var (
	procIsHungAppWindow  = user32dll.NewProc("IsHungAppWindow")
	procEnumWindowsClean = user32dll.NewProc("EnumWindows")
	procIsWindowVisibleC = user32dll.NewProc("IsWindowVisible")
	procGetWindowPid     = user32dll.NewProc("GetWindowThreadProcessId")
	procOpenProcess      = kernel32.NewProc("OpenProcess")
	procQueryImageName   = kernel32.NewProc("QueryFullProcessImageNameW")
	procTerminateProcess = kernel32.NewProc("TerminateProcess")
	procCloseHandle      = kernel32.NewProc("CloseHandle")
	procDnsFlushResolver = syscall.NewLazyDLL("dnsapi.dll").NewProc("DnsFlushResolverCache")
	user32dll            = syscall.NewLazyDLL("user32.dll")
	neverKill            = map[string]bool{"explorer.exe": true, "dwm.exe": true, "applicationframehost.exe": true,
		"csrss.exe": true, "winlogon.exe": true, "searchhost.exe": true, "startmenuexperiencehost.exe": true,
		"shellexperiencehost.exe": true, "textinputhost.exe": true, "deck-server.exe": true}
)

const (
	processTerminate        = 0x0001
	processQueryLimitedInfo = 0x1000
)

type hungApp struct {
	PID  uint32 `json:"pid"`
	Name string `json:"name"`
}

type cleanReport struct {
	TempBytes int64     `json:"tempBytes"`
	TempFiles int       `json:"tempFiles"`
	Hung      []hungApp `json:"hung"`
}

func handleCleanPreview(w http.ResponseWriter, _ *http.Request) {
	bytes, files := walkTemp(false)
	writeJSONResponse(w, cleanReport{TempBytes: bytes, TempFiles: files, Hung: hungApps()})
}

func handleCleanRun(w http.ResponseWriter, _ *http.Request) {
	var closed []hungApp
	for _, a := range hungApps() { // re-checked now: only apps still frozen at this moment
		if killPID(a.PID) {
			closed = append(closed, a)
		}
	}
	bytes, files := walkTemp(true)
	procDnsFlushResolver.Call()
	writeJSONResponse(w, cleanReport{TempBytes: bytes, TempFiles: files, Hung: closed})
}

// walkTemp counts (and with del, removes) Temp files untouched for a day; returns what it freed.
func walkTemp(del bool) (total int64, count int) {
	root := os.TempDir()
	cutoff := time.Now().Add(-tempMinAge)
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
			return nil // unreadable entries and links are left alone
		}
		info, err := d.Info()
		if err != nil || info.ModTime().After(cutoff) {
			return nil
		}
		if del && os.Remove(p) != nil {
			return nil // in use: skip
		}
		total += info.Size()
		count++
		return nil
	})
	if del {
		removeEmptyDirs(root, cutoff)
	}
	return total, count
}

// removeEmptyDirs drops old folders left empty under Temp (deepest first); the root stays.
func removeEmptyDirs(root string, cutoff time.Time) {
	var dirs []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && p != root && d.Type()&fs.ModeSymlink == 0 {
			dirs = append(dirs, p)
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		if info, err := os.Stat(dirs[i]); err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(dirs[i]) // fails harmlessly when not empty
		}
	}
}

// hungApps lists processes owning a visible window Windows reports as not responding.
func hungApps() []hungApp {
	seen := map[uint32]bool{}
	var out []hungApp
	enumWindows(func(hwnd uintptr) bool {
		if v, _, _ := procIsWindowVisibleC.Call(hwnd); v == 0 {
			return true
		}
		if h, _, _ := procIsHungAppWindow.Call(hwnd); h == 0 {
			return true
		}
		var pid uint32
		procGetWindowPid.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == 0 || seen[pid] || pid == uint32(os.Getpid()) {
			return true
		}
		seen[pid] = true
		if name := processName(pid); name != "" && !neverKill[strings.ToLower(name)] {
			out = append(out, hungApp{PID: pid, Name: name})
		}
		return true
	})
	return out
}

func processName(pid uint32) string {
	h, _, _ := procOpenProcess.Call(processQueryLimitedInfo, 0, uintptr(pid))
	if h == 0 {
		return ""
	}
	defer procCloseHandle.Call(h)
	buf := make([]uint16, 512)
	n := uint32(len(buf))
	if ok, _, _ := procQueryImageName.Call(h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); ok == 0 {
		return ""
	}
	return filepath.Base(syscall.UTF16ToString(buf[:n]))
}

func killPID(pid uint32) bool {
	h, _, _ := procOpenProcess.Call(processTerminate, 0, uintptr(pid))
	if h == 0 {
		return false
	}
	defer procCloseHandle.Call(h)
	ok, _, _ := procTerminateProcess.Call(h, 1)
	return ok != 0
}
