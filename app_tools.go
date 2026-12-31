package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"skyrim-mod-loader/internal/store"
	"skyrim-mod-loader/internal/tools"
	"skyrim-mod-loader/internal/vfs"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// ToolView is the frontend-facing shape of a registered external tool. It
// mirrors store.Tool / tools.Tool plus a "missing" flag so the UI can flag a
// tool whose executable has gone away.
type ToolView struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Exe        string `json:"exe"`
	Args       string `json:"args"`
	WorkingDir string `json:"workingDir"`
	UseVfs     bool   `json:"useVfs"`
	Missing    bool   `json:"missing"` // exe not found on disk (computed, not persisted)
}

func toolViewFromStore(t store.Tool) ToolView {
	return ToolView{
		ID:         t.ID,
		Name:       t.Name,
		Kind:       t.Kind,
		Exe:        t.Exe,
		Args:       t.Args,
		WorkingDir: t.WorkingDir,
		UseVfs:     t.UseVfs,
		Missing:    !fileExists(t.Exe),
	}
}

func storeToolFromView(v ToolView) store.Tool {
	return store.Tool{
		ID:         v.ID,
		Name:       strings.TrimSpace(v.Name),
		Kind:       v.Kind,
		Exe:        strings.TrimSpace(v.Exe),
		Args:       strings.TrimSpace(v.Args),
		WorkingDir: strings.TrimSpace(v.WorkingDir),
		UseVfs:     v.UseVfs,
	}
}

// BrowseForToolExe opens a file picker for a tool executable and returns the
// chosen path ("" if cancelled). The frontend uses it when adding a tool by hand.
func (a *App) BrowseForToolExe() (string, error) {
	a.mu.Lock()
	gamePath := a.cfg.GamePath
	a.mu.Unlock()
	return wailsruntime.OpenFileDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title:            "Choose a tool executable",
		DefaultDirectory: gamePath,
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "Executables (*.exe)", Pattern: "*.exe"},
		},
	})
}

// GetTools returns the registered external tools, each annotated with whether
// its executable still exists on disk.
func (a *App) GetTools() []ToolView {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]ToolView, 0, len(a.cfg.Tools))
	for _, t := range a.cfg.Tools {
		out = append(out, toolViewFromStore(t))
	}
	return out
}

// SaveTool adds a new tool or updates an existing one (matched by ID). A blank
// ID means "add"; we assign a stable, unique id derived from the name. Returns
// the saved tool.
func (a *App) SaveTool(v ToolView) (ToolView, error) {
	t := storeToolFromView(v)
	if t.Name == "" {
		return ToolView{}, fmt.Errorf("tool name is required")
	}
	if t.Exe == "" {
		return ToolView{}, fmt.Errorf("tool executable path is required")
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return ToolView{}, fmt.Errorf("storage unavailable")
	}

	if t.ID == "" {
		t.ID = a.uniqueToolIDLocked(t.Name)
		a.cfg.Tools = append(a.cfg.Tools, t)
	} else {
		updated := false
		for i := range a.cfg.Tools {
			if a.cfg.Tools[i].ID == t.ID {
				a.cfg.Tools[i] = t
				updated = true
				break
			}
		}
		if !updated {
			a.cfg.Tools = append(a.cfg.Tools, t)
		}
	}

	if err := a.store.SaveConfig(a.cfg); err != nil {
		return ToolView{}, err
	}
	return toolViewFromStore(t), nil
}

// DeleteTool removes a registered tool by ID.
func (a *App) DeleteTool(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return fmt.Errorf("storage unavailable")
	}
	kept := a.cfg.Tools[:0]
	for _, t := range a.cfg.Tools {
		if t.ID != id {
			kept = append(kept, t)
		}
	}
	a.cfg.Tools = kept
	return a.store.SaveConfig(a.cfg)
}

// DetectTools scans the game folder, mods dir, the loader's own tools folder and
// common install locations for known modding tools, returning those that aren't
// already registered (matched by executable path). The frontend offers these as
// one-click adds.
func (a *App) DetectTools() []ToolView {
	a.mu.Lock()
	gamePath := a.cfg.GamePath
	modsDir := a.cfg.ModsDir
	registered := map[string]bool{}
	for _, t := range a.cfg.Tools {
		registered[strings.ToLower(t.Exe)] = true
	}
	a.mu.Unlock()

	roots := []string{gamePath, modsDir}
	if gamePath != "" {
		roots = append(roots, filepath.Join(gamePath, "Data"), filepath.Join(gamePath, "Tools"))
	}
	if exe, err := os.Executable(); err == nil {
		roots = append(roots, filepath.Join(filepath.Dir(exe), "tools"))
	}

	found := tools.Detect(roots...)
	out := make([]ToolView, 0, len(found))
	for _, t := range found {
		if registered[strings.ToLower(t.Exe)] {
			continue
		}
		out = append(out, ToolView{
			ID:     "", // not yet saved
			Name:   t.Name,
			Kind:   t.Kind,
			Exe:    t.Exe,
			Args:   t.Args,
			UseVfs: t.UseVfs,
		})
	}
	return out
}

// LaunchTool runs a registered tool. VFS-backed tools are started through the
// provider with vfs-hook.dll injected so they see the merged Data tree and the
// active load order, exactly as the game does; non-VFS tools are launched
// directly. Either way we (re)publish the map and deploy root mods first so the
// tool operates on the up-to-date virtual environment.
func (a *App) LaunchTool(id string) error {
	a.mu.Lock()
	var tool *store.Tool
	for i := range a.cfg.Tools {
		if a.cfg.Tools[i].ID == id {
			t := a.cfg.Tools[i]
			tool = &t
			break
		}
	}
	a.mu.Unlock()

	if tool == nil {
		return fmt.Errorf("tool %q not found", id)
	}
	if !fileExists(tool.Exe) {
		return a.setVfsError(fmt.Errorf("%s: executable not found: %s", tool.Name, tool.Exe))
	}

	workDir := tool.WorkingDir
	if workDir == "" {
		workDir = filepath.Dir(tool.Exe)
	}

	// Unified xEdit binaries need a game-mode switch or they show a game picker
	// (or open the wrong game). Ensure one even for older records saved with empty
	// args. Explicit user-chosen modes are preserved.
	launchArgs := tools.EnsureXEditGameMode(tool.Kind, tool.Args)

	if !tool.UseVfs {
		return launchDetached(tool.Exe, launchArgs, workDir)
	}

	// Tools that read your mod set + priority via an MO2 instance (PGPatcher's
	// conflict resolution, DynDOLOD, …) get a freshly-synthesized facade so they
	// see the current order. Best-effort: the tool still runs without it.
	if tool.Kind == "pgpatcher" || tool.Kind == "dyndolod" {
		if err := a.refreshMO2Instance(); err != nil {
			fmt.Fprintf(os.Stderr, "warning: could not refresh MO2 instance for %s: %v\n", tool.Name, err)
		}
	}

	// VFS tools need the live map + root mods in place, just like the game.
	if err := a.deployMap(); err != nil {
		return a.setVfsError(err)
	}
	if err := a.reconcileRoot(); err != nil {
		fmt.Fprintf(os.Stderr, "warning: root mods not deployed for tool %s: %v\n", tool.Name, err)
	}

	provider, err := vfs.NewProvider()
	if err != nil {
		return a.setVfsError(err)
	}

	a.mu.Lock()
	logFull := a.cfg.LogFull
	a.mu.Unlock()

	output, err := provider.LaunchWithDllArgs(tool.Exe, launchArgs, tool.WorkingDir, logFull)
	if err != nil {
		return a.setVfsError(fmt.Errorf("launch %s with VFS: %w\n%s", tool.Name, err, output))
	}
	a.vfsMu.Lock()
	a.vfsError = ""
	a.vfsMu.Unlock()
	return nil
}

// launchDetached starts a non-VFS tool and returns immediately, leaving it
// running independently of the loader. The raw argument string is passed
// through as the command line so quoted paths survive intact.
func launchDetached(exe, args, workDir string) error {
	cmd := exec.Command(exe)
	cmd.Dir = workDir
	if args != "" {
		// Build the command line ourselves so we don't have to (incorrectly)
		// split a user-provided, possibly-quoted argument string.
		cmd.SysProcAttr = &syscall.SysProcAttr{
			CmdLine: fmt.Sprintf(`"%s" %s`, exe, args),
		}
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("launch %s: %w", filepath.Base(exe), err)
	}
	// Don't wait — these are long-running GUI tools. Release the process so we
	// don't leak a zombie wait goroutine.
	_ = cmd.Process.Release()
	return nil
}

// uniqueToolIDLocked derives a filesystem-safe, unique id from a tool name.
// Caller holds a.mu.
func (a *App) uniqueToolIDLocked(name string) string {
	base := store.ProfileIDFromName(name)
	if base == "" {
		base = "tool"
	}
	taken := map[string]bool{}
	for _, t := range a.cfg.Tools {
		taken[t.ID] = true
	}
	id := base
	for n := 2; taken[id]; n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}
