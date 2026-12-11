package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	chromePage    = 2
	fallbackColor = "#4285F4"
)

var (
	chromeMu     sync.Mutex
	chromeCache  *group
	chromeLoaded time.Time
)

// chromeExe finds chrome.exe in the standard per-machine and per-user install locations.
func chromeExe() string {
	for _, base := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")} {
		p := filepath.Join(base, "Google", "Chrome", "Application", "chrome.exe")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// localState holds only the profile fields we need from Chrome's "Local State".
// The file also contains os_crypt keys; they are never decoded into this struct.
type localState struct {
	Profile struct {
		InfoCache map[string]struct {
			Name           string `json:"name"`
			HighlightColor *int64 `json:"profile_highlight_color"`
		} `json:"info_cache"`
		Order []string `json:"profiles_order"`
	} `json:"profile"`
}

// chromeGroup is the auto-built page 2: one button per Chrome profile on this PC.
func chromeGroup() *group {
	chromeMu.Lock()
	defer chromeMu.Unlock()
	statePath := filepath.Join(os.Getenv("LOCALAPPDATA"), "Google", "Chrome", "User Data", "Local State")
	var mod time.Time
	if fi, err := os.Stat(statePath); err == nil {
		mod = fi.ModTime()
	}
	// rebuilt only when Chrome rewrites Local State (profiles added, renamed, recoloured)
	if chromeCache != nil && mod.Equal(chromeLoaded) {
		return chromeCache
	}
	g := &group{Group: "Chrome profiles", Color: fallbackColor, Page: chromePage}
	exe := chromeExe()
	data, err := os.ReadFile(statePath)
	var ls localState
	if exe != "" && err == nil && json.Unmarshal(data, &ls) == nil {
		for _, dir := range profileOrder(ls) {
			p := ls.Profile.InfoCache[dir]
			name := strings.TrimSpace(p.Name)
			if name == "" {
				name = dir
			}
			color := fallbackColor
			if p.HighlightColor != nil {
				color = fmt.Sprintf("#%06X", uint32(*p.HighlightColor)&0xFFFFFF)
			}
			g.Buttons = append(g.Buttons, button{
				ID:      "chrome-" + strings.ToLower(strings.ReplaceAll(dir, " ", "-")),
				Label:   name,
				Sub:     strings.ToLower(dir),
				Icon:    strings.ToUpper(string([]rune(name)[:1])),
				Badge:   true,
				Img:     profileAvatar(dir),
				Color:   color,
				Exe:     exe,
				Profile: dir,
				Args:    []string{"--profile-directory=" + dir},
			})
		}
	}
	chromeCache, chromeLoaded = g, mod
	return g
}

// profileOrder follows Chrome's own profile order, then any profiles missing from it.
func profileOrder(ls localState) []string {
	seen := map[string]bool{}
	var out []string
	for _, d := range ls.Profile.Order {
		if _, ok := ls.Profile.InfoCache[d]; ok && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	for d := range ls.Profile.InfoCache {
		if !seen[d] {
			out = append(out, d)
		}
	}
	return out
}

// launchApp starts a GUI program and lets it take the foreground (we run in the background).
func launchApp(exe string, args []string) error {
	keybdEvent.Call(vkMenu, 0, 0, 0)
	keybdEvent.Call(vkMenu, 0, keyEventKeyUp, 0)
	procAllowSetForeground.Call(asfwAny)
	return exec.Command(exe, args...).Start()
}
