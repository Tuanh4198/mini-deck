// Mini deck server: serves grouped buttons from buttons.json to the phone app and runs the tapped button.
// Listens on 127.0.0.1 only; the phone reaches it through `adb reverse` over USB.
package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	httpPort       = 8765
	listenAddr     = ":8765" // USB arrives on 127.0.0.1; Wi-Fi requests must be signed (see auth.go)
	adbPath        = `C:\tmp\platform-tools\platform-tools\adb.exe`
	gitBash        = `C:\Program Files\Git\bin\bash.exe`
	terminalWindow = "deck" // all deck tabs open in one Windows Terminal window
	createNoWindow = 0x08000000
	keyEventKeyUp  = 0x0002
)

type button struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Sub     string   `json:"sub,omitempty"`
	Icon    string   `json:"icon"`
	Cmd     string   `json:"cmd,omitempty"`     // hidden shell command, run via cmd /C
	Keys    []string `json:"keys,omitempty"`    // virtual-key codes pressed together, e.g. ["0x11","0x43"] = Ctrl+C
	Term    []string `json:"term,omitempty"`    // ["bash"|"cmd"|"exec", script or program, args...] in a terminal tab
	Badge   bool     `json:"badge,omitempty"`   // draw Icon as a round letter badge in Color
	Img     string   `json:"img,omitempty"`     // base64 PNG avatar, shown instead of the badge letter
	Confirm string   `json:"confirm,omitempty"` // phone asks this question before running (e.g. shutdown)
	Right   bool     `json:"right,omitempty"`   // phone places the button in the last column of its row
	Color   string   `json:"color,omitempty"`   // per-button accent, overrides the group colour
	Hero    bool     `json:"hero,omitempty"`    // stand-out button: filled with its colour, thicker glowing border
	Exe     string   `json:"-"`                 // GUI program to launch (auto-built buttons only)
	Args    []string `json:"-"`
	Profile string   `json:"-"`            // Chrome profile directory (auto-built Chrome buttons)
	Fx      string   `json:"fx,omitempty"` // reaction effect drawn over the PC screen, e.g. "rocket"
}

type group struct {
	Group   string   `json:"group"`
	Color   string   `json:"color"`
	Page    int      `json:"page,omitempty"` // swipe page, 1 = first (default)
	Buttons []button `json:"buttons"`
}

type publicButton struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Sub     string `json:"sub"`
	Icon    string `json:"icon"`
	Badge   bool   `json:"badge,omitempty"`
	Img     string `json:"img,omitempty"`
	Confirm string `json:"confirm,omitempty"`
	Right   bool   `json:"right,omitempty"`
	Color   string `json:"color,omitempty"`
}

type publicGroup struct {
	Group   string         `json:"group"`
	Color   string         `json:"color"`
	Page    int            `json:"page"`
	Buttons []publicButton `json:"buttons"`
}

var (
	configPath string
	keybdEvent = syscall.NewLazyDLL("user32.dll").NewProc("keybd_event")
)

// groupsCache keeps the parsed config and its JSON for the phone until buttons.json or the Chrome
// profiles change, so the 3-second poll costs a stat call and, when nothing changed, a bodiless 304.
var groupsCache struct {
	sync.Mutex
	mod    time.Time
	chrome *group
	groups []group
	body   []byte
	etag   string
}

func loadGroups() ([]group, error) {
	groups, _, _, err := cachedGroups()
	return groups, err
}

func cachedGroups() ([]group, []byte, string, error) {
	fi, err := os.Stat(configPath)
	if err != nil {
		return nil, nil, "", err
	}
	cg := chromeGroup()
	c := &groupsCache
	c.Lock()
	defer c.Unlock()
	if c.groups != nil && fi.ModTime().Equal(c.mod) && cg == c.chrome {
		return c.groups, c.body, c.etag, nil
	}
	groups, err := parseGroups(cg)
	if err != nil {
		return nil, nil, "", err
	}
	body, err := json.Marshal(publicGroups(groups))
	if err != nil {
		return nil, nil, "", err
	}
	sum := sha256.Sum256(body)
	c.mod, c.chrome, c.groups, c.body, c.etag = fi.ModTime(), cg, groups, body, `"`+hex.EncodeToString(sum[:8])+`"`
	return groups, body, c.etag, nil
}

func parseGroups(cg *group) ([]group, error) {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, err
	}
	var groups []group
	if err := json.Unmarshal(data, &groups); err != nil {
		return nil, err
	}
	for i := range groups {
		if groups[i].Page < 1 {
			groups[i].Page = 1
		}
	}
	if len(cg.Buttons) > 0 {
		groups = append(groups, *cg)
	}
	return groups, nil
}

func hidden(cmd *exec.Cmd) *exec.Cmd {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return cmd
}

// pressKeys holds every key down in order, then releases them in reverse (a chord such as Ctrl+Shift+S).
func pressKeys(codes []string) error {
	vks := make([]uintptr, 0, len(codes))
	for _, c := range codes {
		vk, err := strconv.ParseUint(c, 0, 8)
		if err != nil {
			return fmt.Errorf("mã phím %q không hợp lệ", c)
		}
		vks = append(vks, uintptr(vk))
	}
	for _, vk := range vks {
		keybdEvent.Call(vk, 0, 0, 0)
	}
	for i := len(vks) - 1; i >= 0; i-- {
		keybdEvent.Call(vks[i], 0, keyEventKeyUp, 0)
	}
	return nil
}

// openTerminal runs a PHOENIX_ROOT script in a new Windows Terminal tab that stays open to show the result.
func openTerminal(b button) error {
	if len(b.Term) > 0 && b.Term[0] == "here" { // ["here"] default shell, ["here", "bash"] Git Bash
		return openShellHere(b.Label, b.Term[1:])
	}
	if len(b.Term) < 2 {
		return fmt.Errorf("nút %s: term cần [shell, script, ...]", b.ID)
	}
	root := os.Getenv("PHOENIX_ROOT")
	if root == "" {
		return fmt.Errorf("chưa đặt biến môi trường PHOENIX_ROOT")
	}
	script := filepath.Join(root, filepath.FromSlash(b.Term[1])) // unused by "exec"
	// Fixed tab title (bash would rename it) so focusTerminal can find the window reliably.
	args := []string{"-w", terminalWindow, "nt", "--title", b.Label, "--suppressApplicationTitle", "-d", root}
	switch b.Term[0] {
	case "bash":
		// deck-run.sh keeps the tab open after the script ends so the push/MR result can be read.
		// Plain arguments only: wt re-splits its command line, so no inline shell strings or `;`.
		args = append(args, gitBash, filepath.Join(filepath.Dir(configPath), "deck-run.sh"), script)
		args = append(args, b.Term[2:]...)
	case "exec":
		// A program on PATH (not a PHOENIX_ROOT script), e.g. ["exec", "cswap", "list"].
		args = append(args, gitBash, filepath.Join(filepath.Dir(configPath), "deck-run.sh"))
		args = append(args, b.Term[1:]...)
	case "cmd":
		args = append(args, "cmd", "/k", script)
		args = append(args, b.Term[2:]...)
	default:
		return fmt.Errorf("nút %s: shell %q không hỗ trợ", b.ID, b.Term[0])
	}
	if err := exec.Command("wt", args...).Start(); err != nil {
		return err
	}
	go focusTerminal(b.Label)
	return nil
}

func runButton(b button) error {
	switch {
	case b.Fx != "":
		return playEffect(b.Fx)
	case b.Profile != "":
		return openChromeProfile(b.Exe, b.Profile)
	case b.Exe != "":
		return launchApp(b.Exe, b.Args)
	case len(b.Keys) > 0:
		return pressKeys(b.Keys)
	case len(b.Term) > 0:
		return openTerminal(b)
	case b.Cmd != "":
		return hidden(exec.Command("cmd", "/C", b.Cmd)).Start()
	}
	return fmt.Errorf("nút %s chưa có keys, term hoặc cmd", b.ID)
}

func handleButtons(w http.ResponseWriter, r *http.Request) {
	_, body, etag, err := cachedGroups()
	if err != nil {
		http.Error(w, "buttons.json: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(body)
}

func publicGroups(groups []group) []publicGroup {
	out := make([]publicGroup, 0, len(groups))
	for _, g := range groups {
		pg := publicGroup{Group: g.Group, Color: g.Color, Page: g.Page, Buttons: make([]publicButton, 0, len(g.Buttons))}
		for _, b := range g.Buttons {
			pg.Buttons = append(pg.Buttons, publicButton{
				ID: b.ID, Label: b.Label, Sub: b.Sub, Icon: b.Icon, Badge: b.Badge, Img: b.Img, Color: b.Color, Confirm: b.Confirm, Right: b.Right,
			})
		}
		out = append(out, pg)
	}
	return out
}

func handleRun(w http.ResponseWriter, r *http.Request) {
	groups, err := loadGroups()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	id := r.PathValue("id")
	for _, g := range groups {
		for _, b := range g.Buttons {
			if b.ID != id {
				continue
			}
			if err := runButton(b); err != nil {
				log.Printf("run %s: %v", id, err)
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	http.NotFound(w, r)
}

// keepReverse re-applies `adb reverse` whenever a phone is plugged in. It listens to the adb
// server's device tracker (one idle TCP socket) instead of spawning adb.exe every few seconds.
func keepReverse() {
	for {
		if err := trackDevices(); err != nil {
			// adb server not running yet: one adb.exe call starts it (and applies the reverse)
			_ = hidden(exec.Command(adbPath, "reverse", "tcp:8765", "tcp:8765")).Run()
			time.Sleep(adbRetry)
		}
	}
}

const adbRetry = 10 * time.Second

// trackDevices blocks on host:track-devices and runs `adb reverse` each time a device comes online.
func trackDevices() error {
	c, err := net.DialTimeout("tcp", "127.0.0.1:5037", 2*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	const req = "host:track-devices"
	if _, err := fmt.Fprintf(c, "%04x%s", len(req), req); err != nil {
		return err
	}
	r := bufio.NewReader(c)
	status := make([]byte, 4)
	if _, err := io.ReadFull(r, status); err != nil || string(status) != "OKAY" {
		return fmt.Errorf("adb track-devices refused")
	}
	online := map[string]bool{}
	for {
		var hexLen [4]byte
		if _, err := io.ReadFull(r, hexLen[:]); err != nil {
			return err
		}
		n, err := strconv.ParseUint(string(hexLen[:]), 16, 32)
		if err != nil {
			return err
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(r, body); err != nil {
			return err
		}
		now := map[string]bool{}
		var fresh []string
		for _, line := range strings.Split(string(body), "\n") {
			if f := strings.Fields(line); len(f) == 2 && f[1] == "device" {
				now[f[0]] = true
				if !online[f[0]] {
					fresh = append(fresh, f[0])
				}
			}
		}
		online = now
		for _, serial := range fresh {
			_ = hidden(exec.Command(adbPath, "-s", serial, "reverse", "tcp:8765", "tcp:8765")).Run()
		}
	}
}

const maxPairBody = 4 << 10

// handlePair (USB only) registers the phone and hands it this PC's id, name and a fresh shared key.
func handlePair(s *store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			PhoneID string `json:"phoneId"`
			Name    string `json:"name"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPairBody)).Decode(&req); err != nil ||
			len(req.PhoneID) < 16 || len(req.PhoneID) > 64 || len(req.Name) > 64 {
			http.Error(w, "yêu cầu ghép đôi không hợp lệ", http.StatusBadRequest)
			return
		}
		key, err := s.pair(req.PhoneID, req.Name)
		if err != nil {
			log.Printf("pair %s: %v", req.PhoneID, err)
			http.Error(w, "không lưu được ghép đôi", http.StatusInternalServerError)
			return
		}
		log.Printf("paired phone %s (%s)", req.Name, req.PhoneID)
		writeJSONResponse(w, map[string]any{
			"pcId": s.self.PCID, "name": s.self.Name, "key": key, "addrs": directAddrs(httpPort),
		})
	}
}

// handleInfo (USB only) identifies this PC and lists its LAN/Tailscale addresses for the phone to remember.
func handleInfo(s *store) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		writeJSONResponse(w, map[string]any{"pcId": s.self.PCID, "name": s.self.Name, "addrs": directAddrs(httpPort)})
	}
}

// handleTime lets the phone measure its clock offset when it reaches the PC without a beacon.
// pcId lets the phone check it reached the PC it expects (the beacon already broadcasts it).
func (s *store) handleTime(w http.ResponseWriter, _ *http.Request) {
	writeJSONResponse(w, map[string]any{"now": time.Now().UnixMilli(), "pcId": s.self.PCID})
}

func writeJSONResponse(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

const maxLogBytes = 1 << 20

// openLog sends log output and any fatal crash report to deck-server.log beside the exe
// (the server runs without a console); the file is restarted once it passes 1 MB.
func openLog(dir string) {
	p := filepath.Join(dir, "deck-server.log")
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if fi, err := os.Stat(p); err == nil && fi.Size() > maxLogBytes {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(p, flags, 0o644)
	if err != nil {
		return
	}
	log.SetOutput(f)
	_ = debug.SetCrashOutput(f, debug.CrashOptions{})
	log.Printf("start pid %d", os.Getpid())
}

func main() {
	if len(os.Args) == 3 && os.Args[1] == "-install-vdd" {
		runVDDSetup(os.Args[2])
		return
	}
	initOverlay()
	exe, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	dir := filepath.Dir(exe)
	openLog(dir)
	configPath = filepath.Join(dir, "buttons.json")
	s, err := openStore(dir)
	if err != nil {
		log.Fatalf("identity/paired: %v", err)
	}
	nonces := &nonceCache{seen: map[string]time.Time{}}

	go keepReverse()
	go beacon(s.self, httpPort)
	go watchScreen()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /info", usbOnly(handleInfo(s)))
	mux.HandleFunc("POST /pair", usbOnly(handlePair(s)))
	mux.HandleFunc("GET /time", privateOnly(s.handleTime))
	mux.HandleFunc("GET /buttons", guard(s, nonces, handleButtons))
	mux.HandleFunc("POST /run/{id}", guard(s, nonces, handleRun))
	mux.HandleFunc("GET /stats", guard(s, nonces, handleStats))
	mux.HandleFunc("GET /clean", guard(s, nonces, handleCleanPreview))
	mux.HandleFunc("POST /clean", guard(s, nonces, handleCleanRun))
	mux.HandleFunc("GET /screen/state", guard(s, nonces, handleScreenState))
	mux.HandleFunc("POST /screen/on", guard(s, nonces, handleScreenOn))
	mux.HandleFunc("POST /screen/off", guard(s, nonces, handleScreenOff))
	mux.HandleFunc("GET /screen/stream", guard(s, nonces, handleScreenStream))
	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
	}
	log.Printf("mini deck %s (%s) on %s", s.self.Name, s.self.PCID, listenAddr)
	log.Fatal(srv.ListenAndServe())
}
