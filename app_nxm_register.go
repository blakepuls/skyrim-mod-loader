package main

import (
	"bufio"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/options"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows/registry"
)

// nxm:// is registered per-user under HKCU so no admin rights are needed. This
// is what makes the Nexus "Mod Manager Download" button launch (or focus) this
// app with the download link.

const nxmProtocolKey = `Software\Classes\nxm`
const nxmForwardAddress = "127.0.0.1:37142"
const nxmForwardMagic = "SML-NXM/1"

// NxmHandlerStatus is a diagnostics payload for Settings. A stale handler path
// is the most common cause of browser clicks spawning a tiny process that exits.
type NxmHandlerStatus struct {
	Registered     bool   `json:"registered"`
	Executable     string `json:"executable"`
	Command        string `json:"command"`
	ForwardAddress string `json:"forwardAddress"`
	LogPath        string `json:"logPath"`
	Error          string `json:"error,omitempty"`
}

// RegisterNXMHandler registers this executable as the handler for nxm:// links.
// Per-user (HKCU), idempotent, no elevation required.
func (a *App) RegisterNXMHandler() error {
	exe, err := nxmHandlerExecutable()
	if err != nil {
		return err
	}

	root, _, err := registry.CreateKey(registry.CURRENT_USER, nxmProtocolKey, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("create nxm key: %w", err)
	}
	defer root.Close()
	if err := root.SetStringValue("", "URL:NXM Protocol"); err != nil {
		return err
	}
	if err := root.SetStringValue("URL Protocol", ""); err != nil {
		return err
	}

	cmdKey, _, err := registry.CreateKey(registry.CURRENT_USER, nxmProtocolKey+`\shell\open\command`, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("create nxm command key: %w", err)
	}
	defer cmdKey.Close()
	command := fmt.Sprintf(`"%s" "%%1"`, exe)
	if err := cmdKey.SetStringValue("", command); err != nil {
		return err
	}
	logNXM("registered handler command=%q", command)
	return nil
}

// NxmHandlerRegistered reports whether this exe is the current nxm:// handler.
func (a *App) NxmHandlerRegistered() bool {
	return a.NxmHandlerStatus().Registered
}

// NxmHandlerStatus reports the current exe and the registered nxm:// command.
func (a *App) NxmHandlerStatus() NxmHandlerStatus {
	exe, err := nxmHandlerExecutable()
	if err != nil {
		return NxmHandlerStatus{LogPath: nxmLogPath(), ForwardAddress: nxmForwardAddress, Error: err.Error()}
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, nxmProtocolKey+`\shell\open\command`, registry.QUERY_VALUE)
	if err != nil {
		return NxmHandlerStatus{Executable: exe, LogPath: nxmLogPath(), ForwardAddress: nxmForwardAddress, Error: err.Error()}
	}
	defer k.Close()
	cmd, _, err := k.GetStringValue("")
	if err != nil {
		return NxmHandlerStatus{Executable: exe, LogPath: nxmLogPath(), ForwardAddress: nxmForwardAddress, Error: err.Error()}
	}
	return NxmHandlerStatus{
		Registered:     strings.Contains(strings.ToLower(cmd), strings.ToLower(exe)),
		Executable:     exe,
		Command:        cmd,
		ForwardAddress: nxmForwardAddress,
		LogPath:        nxmLogPath(),
	}
}

// onSecondInstance fires when the user clicks another nxm:// link while the app
// is already running. Wails passes the new process's args here; we pull the
// link out and install it in the existing window.
func (a *App) onSecondInstance(data options.SecondInstanceData) {
	logNXM("wails second instance args=%s", redactArgs(data.Args))
	a.showWindowForNXM()
	if url := findNxmArg(data.Args); url != "" {
		a.handleNXMWhenReady(url)
		return
	}
	a.emitNexusError(nil, "Windows opened Skyrim Mod Loader, but did not pass an nxm:// download link.")
}

// ConsumeStartupNXM returns an nxm:// link this process was launched with (first
// launch via the protocol, before the window existed) and clears it. The
// frontend calls this once on mount so the install event has a listener.
func (a *App) ConsumeStartupNXM() string {
	a.nexusMu.Lock()
	a.nxmReady = true
	urls := make([]string, 0, 1+len(a.nxmQueue))
	if a.startupNxm != "" {
		urls = append(urls, a.startupNxm)
	}
	urls = append(urls, a.nxmQueue...)
	url := ""
	if len(urls) > 0 {
		url = urls[0]
	}
	a.startupNxm = ""
	a.nxmQueue = nil
	a.nexusMu.Unlock()
	logNXM("frontend ready; draining %d queued nxm link(s)", len(urls))
	for _, pending := range urls {
		a.HandleNXM(pending)
	}
	return url
}

func (a *App) handleNXMWhenReady(url string) {
	a.nexusMu.Lock()
	ready := a.nxmReady
	if !ready {
		a.nxmQueue = append(a.nxmQueue, url)
	}
	a.nexusMu.Unlock()
	if ready {
		logNXM("handling nxm immediately url=%s", redactNXMArg(url))
		a.HandleNXM(url)
		return
	}
	logNXM("queued nxm until frontend ready url=%s", redactNXMArg(url))
}

func (a *App) showWindowForNXM() {
	if a.ctx == nil {
		return
	}
	wailsruntime.WindowShow(a.ctx)
	wailsruntime.WindowUnminimise(a.ctx)
}

// findNxmArg returns the first nxm:// argument in args, or "".
func findNxmArg(args []string) string {
	for _, arg := range args {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(arg)), "nxm://") {
			return strings.TrimSpace(arg)
		}
	}
	return ""
}

func nxmHandlerExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if strings.EqualFold(filepath.Base(exe), "skyrim-mod-loader-dev.exe") {
		candidate := filepath.Join(filepath.Dir(exe), "skyrim-mod-loader.exe")
		if fileExists(candidate) {
			logNXM("using production handler from dev exe current=%q handler=%q", exe, candidate)
			return candidate, nil
		}
	}
	return exe, nil
}

func forwardNXMToRunningInstance(raw string) bool {
	conn, err := net.DialTimeout("tcp", nxmForwardAddress, 350*time.Millisecond)
	if err != nil {
		logNXM("forward dial failed addr=%s err=%v", nxmForwardAddress, err)
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(1200 * time.Millisecond))
	if _, err := fmt.Fprintf(conn, "%s\n%s\n", nxmForwardMagic, strings.TrimSpace(raw)); err != nil {
		logNXM("forward write failed err=%v", err)
		return false
	}
	reply, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		logNXM("forward reply failed err=%v", err)
		return false
	}
	if strings.TrimSpace(reply) != "OK" {
		logNXM("forward rejected reply=%q", strings.TrimSpace(reply))
		return false
	}
	return true
}

func (a *App) startNXMForwardServer() {
	ln, err := net.Listen("tcp", nxmForwardAddress)
	if err != nil {
		logNXM("forward listener unavailable addr=%s err=%v", nxmForwardAddress, err)
		return
	}
	a.nexusMu.Lock()
	a.nxmListener = ln
	a.nexusMu.Unlock()
	logNXM("forward listener started addr=%s", ln.Addr().String())
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				logNXM("forward listener stopped err=%v", err)
				return
			}
			go a.handleNXMForwardConn(conn)
		}
	}()
}

func (a *App) stopNXMForwardServer() {
	a.nexusMu.Lock()
	ln := a.nxmListener
	a.nxmListener = nil
	a.nexusMu.Unlock()
	if ln != nil {
		_ = ln.Close()
		logNXM("forward listener closed")
	}
}

func (a *App) handleNXMForwardConn(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	r := bufio.NewReader(conn)
	magic, err := r.ReadString('\n')
	if err != nil || strings.TrimSpace(magic) != nxmForwardMagic {
		_, _ = fmt.Fprintln(conn, "ERR")
		logNXM("forward server rejected bad magic err=%v", err)
		return
	}
	raw, err := r.ReadString('\n')
	if err != nil {
		_, _ = fmt.Fprintln(conn, "ERR")
		logNXM("forward server missing url err=%v", err)
		return
	}
	raw = strings.TrimSpace(raw)
	if findNxmArg([]string{raw}) == "" {
		_, _ = fmt.Fprintln(conn, "ERR")
		logNXM("forward server rejected non-nxm payload")
		return
	}
	_, _ = fmt.Fprintln(conn, "OK")
	logNXM("forward server accepted url=%s", redactNXMArg(raw))
	a.showWindowForNXM()
	a.handleNXMWhenReady(raw)
}

func nxmLogPath() string {
	return filepath.Join(os.TempDir(), "SkyrimModLoader-nxm.log")
}

func logNXM(format string, args ...any) {
	f, err := os.OpenFile(nxmLogPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "%s "+format+"\n", append([]any{time.Now().Format(time.RFC3339)}, args...)...)
}

func redactArgs(args []string) string {
	out := make([]string, 0, len(args))
	for _, arg := range args {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(arg)), "nxm://") {
			out = append(out, redactNXMArg(arg))
		} else {
			out = append(out, arg)
		}
	}
	return strings.Join(out, " ")
}

func redactNXMArg(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "nxm") {
		return "<invalid nxm>"
	}
	q := u.Query()
	flags := []string{}
	if q.Get("key") != "" {
		flags = append(flags, "key=present")
	}
	if q.Get("expires") != "" {
		flags = append(flags, "expires=present")
	}
	if q.Get("user_id") != "" {
		flags = append(flags, "user_id=present")
	}
	redacted := "nxm://" + u.Host + u.EscapedPath()
	if len(flags) > 0 {
		redacted += "?" + strings.Join(flags, "&")
	}
	return redacted
}
