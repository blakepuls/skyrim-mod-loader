package main

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"skyrim-mod-loader/internal/modinstall"
)

// GenOutput is one registered generator tool's dedicated output path (under the
// stable junction), shown so the user can copy it straight into the tool.
type GenOutput struct {
	Name string `json:"name"` // tool display name
	Path string `json:"path"` // <linkPath>\<ToolFolder>
}

// OverwriteInfo summarizes the active pack's overwrite directory for the UI.
type OverwriteInfo struct {
	Path       string      `json:"path"`
	LinkPath   string      `json:"linkPath"` // stable junction to point generator tool output at (follows the active pack)
	GenOutputs []GenOutput `json:"genOutputs"`
	FileCount  int         `json:"fileCount"`
	Empty      bool        `json:"empty"`
}

// overwriteDirForActive returns the active pack's overwrite directory path.
func (a *App) overwriteDirForActive() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return "", fmt.Errorf("storage unavailable")
	}
	return a.store.OverwriteDir(a.cfg.ActiveProfile), nil
}

// GetOverwriteInfo reports how many captured files the active pack's overwrite
// directory holds. Files written here are VFS writes the game or a tool made
// under Data\ (FNIS/DynDOLOD/BodySlide output, edited plugins, …).
func (a *App) GetOverwriteInfo() OverwriteInfo {
	dir, err := a.overwriteDirForActive()
	if err != nil {
		return OverwriteInfo{Empty: true}
	}
	a.mu.Lock()
	link := ""
	var gens []GenOutput
	if a.store != nil {
		link = a.store.ActiveOutputLink()
		for _, t := range a.cfg.Tools {
			if folder, ok := generatorOutputNames[t.Kind]; ok {
				gens = append(gens, GenOutput{Name: t.Name, Path: filepath.Join(link, folder)})
			}
		}
	}
	a.mu.Unlock()
	n := countFiles(dir)
	return OverwriteInfo{Path: dir, LinkPath: link, GenOutputs: gens, FileCount: n, Empty: n == 0}
}

// OpenToolOutputLink opens the stable generator-output junction in Explorer,
// (re)pointing it at the active pack first so the path is valid.
func (a *App) OpenToolOutputLink() error {
	a.repointActiveOutput()
	a.mu.Lock()
	st := a.store
	a.mu.Unlock()
	if st == nil {
		return fmt.Errorf("storage unavailable")
	}
	return exec.Command("explorer", st.ActiveOutputLink()).Start()
}

// OpenOverwriteFolder opens the active pack's overwrite directory in Explorer.
func (a *App) OpenOverwriteFolder() error {
	dir, err := a.overwriteDirForActive()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// Detached: Explorer outlives this call.
	return exec.Command("explorer", dir).Start()
}

// ClearOverwrite deletes everything in the active pack's overwrite directory,
// leaving the (empty) directory in place.
func (a *App) ClearOverwrite() error {
	dir, err := a.overwriteDirForActive()
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		if rerr := os.RemoveAll(filepath.Join(dir, e.Name())); rerr != nil && err == nil {
			err = rerr
		}
	}
	return err
}

// ConvertOverwriteToMod moves the captured overwrite contents into a new managed
// mod, so generated output (LOD meshes, body meshes, FNIS behaviors) becomes a
// first-class, reorderable mod instead of a loose capture. The overwrite dir is
// emptied on success. Returns the new mod's id.
func (a *App) ConvertOverwriteToMod(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("enter a name for the mod")
	}
	dir, err := a.overwriteDirForActive()
	if err != nil {
		return err
	}
	if countFiles(dir) == 0 {
		return fmt.Errorf("overwrite is empty — nothing to convert")
	}

	a.mu.Lock()
	modsDir := a.cfg.ModsDir
	a.mu.Unlock()

	// Stage under a temp folder named as the user wants, so InstallFolder names
	// the mod from it, then copy the overwrite tree in.
	staging := filepath.Join(os.TempDir(), "sml-overwrite-"+sanitizeForDir(name))
	if err := os.RemoveAll(staging); err != nil {
		return fmt.Errorf("prepare staging: %w", err)
	}
	if err := copyTree(dir, staging); err != nil {
		return fmt.Errorf("stage overwrite: %w", err)
	}
	defer os.RemoveAll(staging)

	if _, err := modinstall.InstallFolder(staging, modsDir, nil); err != nil {
		return fmt.Errorf("install captured output as a mod: %w", err)
	}

	// Output is now a mod — clear the capture so it isn't double-applied.
	if err := a.ClearOverwrite(); err != nil {
		fmt.Fprintf(os.Stderr, "warning: converted to mod but could not clear overwrite: %v\n", err)
	}
	a.rescan()
	return nil
}

// countFiles returns the number of regular files anywhere under dir (0 if absent).
func countFiles(dir string) int {
	n := 0
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

// copyTree recursively copies the contents of src into dst.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(path, target)
	})
}

// sanitizeForDir makes a name safe for a temp folder segment.
func sanitizeForDir(s string) string {
	repl := func(r rune) rune {
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			return '_'
		}
		return r
	}
	return strings.Map(repl, s)
}
