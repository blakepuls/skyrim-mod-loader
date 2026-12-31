package vfs

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// HookLog is the parsed state of %TEMP%\vfs-hook.log, written by vfs-hook.dll
// inside the game process. It is the user-visible proof that injection and
// redirection are actually happening.
type HookLog struct {
	LogPath         string   `json:"logPath"`
	Exists          bool     `json:"exists"`
	Attached        bool     `json:"attached"`
	Pid             int      `json:"pid"`
	ProcessPath     string   `json:"processPath"`
	MapLoaded       bool     `json:"mapLoaded"`
	HooksInstalled  bool     `json:"hooksInstalled"`
	Ready           bool     `json:"ready"`
	Detached        bool     `json:"detached"`
	RedirectCount   int      `json:"redirectCount"`
	RecentRedirects []string `json:"recentRedirects"`
}

// HookLogPath returns the path the DLL writes its log to. The DLL uses the
// game process' %TEMP%, which is the same as ours (same user).
func HookLogPath() string {
	return filepath.Join(os.TempDir(), "vfs-hook.log")
}

const maxRecentRedirects = 400

// ReadHookLog parses the hook log. Missing file is not an error.
func ReadHookLog() HookLog {
	hl := HookLog{LogPath: HookLogPath()}

	data, err := os.ReadFile(hl.LogPath)
	if err != nil {
		return hl
	}
	hl.Exists = true

	// The DLL writes UTF-8 with BOM (ccs=UTF-8) in text mode (\r\n).
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})

	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimRight(raw, "\r")
		switch {
		case strings.Contains(line, "=== VFS Hook attached ==="):
			hl.Attached = true
		case strings.HasPrefix(line, "Process: "):
			hl.ProcessPath = strings.TrimPrefix(line, "Process: ")
		case strings.HasPrefix(line, "PID: "):
			hl.Pid, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "PID: ")))
		case strings.HasPrefix(line, "Shared map loaded"):
			hl.MapLoaded = true
		case strings.HasPrefix(line, "DetourTransactionCommit:") && strings.Contains(line, "OK"):
			hl.HooksInstalled = true
		case strings.Contains(line, "=== VFS Hook ready ==="):
			hl.Ready = true
		case strings.Contains(line, "=== VFS Hook detached ==="):
			hl.Detached = true
		case strings.HasPrefix(line, "[probe] "):
			// Every Data-relative access the hook saw. "hit" / "dir-open
			// redirect" lines are real redirects; "miss" lines are the game
			// falling through to vanilla. Stream them all so the feed is a loud
			// live debug view; count only the redirects for the headline number.
			if strings.Contains(line, " hit ") || strings.Contains(line, "dir-open redirect ") {
				hl.RedirectCount++
			}
			hl.RecentRedirects = append(hl.RecentRedirects, line)
			if len(hl.RecentRedirects) > maxRecentRedirects {
				hl.RecentRedirects = hl.RecentRedirects[1:]
			}
		}
	}
	return hl
}
