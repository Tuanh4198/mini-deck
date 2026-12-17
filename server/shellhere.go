package main

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// The "Shell ở đây" button: a Windows Terminal tab in the folder of the front-most File Explorer
// window (z-order, so pressing the phone does not matter); the home folder when none is open.

const explorerClass = "CabinetWClass"

// openShellHere opens the user's default terminal profile in the current Explorer folder.
func openShellHere(title string, shell []string) error {
	dir := explorerFolder()
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	args := []string{"-w", terminalWindow, "nt", "--title", title, "--suppressApplicationTitle", "-d", dir}
	if len(shell) > 0 && shell[0] == "bash" {
		args = append(args, gitBash, "--login", "-i") // login shell keeps the user's profile; -d sets the folder
	}
	if err := exec.Command("wt", args...).Start(); err != nil {
		return err
	}
	go focusTerminal(title)
	return nil
}

// explorerFolder returns the file-system folder shown by the front-most Explorer window, or "".
func explorerFolder() string {
	var hwnd uintptr
	enumWindows(func(h uintptr) bool { // top of the z-order first
		if v, _, _ := procIsWindowVisible.Call(h); v != 0 && windowString(procGetClassName, h) == explorerClass {
			hwnd = h
			return false
		}
		return true
	})
	if hwnd == 0 {
		return ""
	}
	// Shell.Application is the supported way to ask Explorer for a window's folder.
	script := "$h=" + strconv.FormatUint(uint64(hwnd), 10) + ";" +
		"(New-Object -ComObject Shell.Application).Windows() | Where-Object { $_.HWND -eq $h } |" +
		" Select-Object -First 1 | ForEach-Object { $_.Document.Folder.Self.Path }"
	out, err := hidden(exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)).Output()
	if err != nil {
		return ""
	}
	dir := strings.TrimSpace(string(out))
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() { // "This PC", Recycle Bin… have no folder
		return ""
	}
	return dir
}
