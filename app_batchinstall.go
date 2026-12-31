package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"skyrim-mod-loader/internal/modinstall"
)

// StagedMod describes one archive sitting in a downloads folder, classified for
// the batch installer: whether it's a plain or FOMOD mod, whether a mod folder
// of the same name already exists, and (for FOMOD) the auto-computed
// "recommended defaults" selection the batch install would apply.
type StagedMod struct {
	Path       string   `json:"path"`
	File       string   `json:"file"`
	Name       string   `json:"name"` // suggested mod folder name
	Kind       string   `json:"kind"` // "simple" | "fomod"
	Installed  bool     `json:"installed"`
	Steps      int      `json:"steps"`      // FOMOD install-step count (0 = simple)
	DefaultSel []string `json:"defaultSel"` // FOMOD option ids the batch install would pick
	Err        string   `json:"err,omitempty"`
}

// ScanStagedDir lists the installable archives in dir (.7z/.zip/.rar), classifies
// each with the FOMOD inspector, flags ones already present in the mods folder,
// and precomputes a recommended-defaults selection for FOMOD installers. It's the
// read-only backing for the temporary batch-installer panel; nothing is written.
func (a *App) ScanStagedDir(dir string) ([]StagedMod, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil, fmt.Errorf("no folder given")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	a.mu.Lock()
	modsDir := a.cfg.ModsDir
	a.mu.Unlock()

	out := make([]StagedMod, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		low := strings.ToLower(e.Name())
		if !strings.HasSuffix(low, ".7z") && !strings.HasSuffix(low, ".zip") && !strings.HasSuffix(low, ".rar") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		item := StagedMod{Path: p, File: e.Name()}

		insp, err := modinstall.Inspect(p)
		if err != nil {
			item.Err = err.Error()
			out = append(out, item)
			continue
		}
		item.Kind = string(insp.Kind)
		item.Name = insp.SuggestedID
		if modsDir != "" && insp.SuggestedID != "" {
			item.Installed = isDir(filepath.Join(modsDir, insp.SuggestedID))
		}
		if insp.Kind == modinstall.KindFomod && insp.Fomod != nil {
			item.Steps = len(insp.Fomod.Steps)
			item.DefaultSel = modinstall.DefaultSelection(insp.Fomod)
		}
		out = append(out, item)
	}

	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].File) < strings.ToLower(out[j].File) })
	return out, nil
}
