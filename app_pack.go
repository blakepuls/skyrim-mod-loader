package main

import (
	"fmt"
	"os"
	"path/filepath"

	"skyrim-mod-loader/internal/modinstall"
	"skyrim-mod-loader/internal/modmeta"
	"skyrim-mod-loader/internal/pack"
	"skyrim-mod-loader/internal/store"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// ExportPack bundles the active profile (mods, order, enabled state, provenance)
// into a single self-contained .smlpack the user picks a location for. Returns
// the written path, or "" if the user cancelled the save dialog.
func (a *App) ExportPack() (string, error) {
	a.mu.Lock()
	name := a.profile.Name
	if name == "" {
		name = a.profile.ID
	}
	modsDir := a.cfg.ModsDir
	manifest := a.buildManifestLocked(name)
	bgPath := ""
	extras := pack.Extras{}
	if a.store != nil {
		if a.profile.Background != "" {
			bgPath = filepath.Join(a.store.BackgroundsDir(), a.profile.Background)
		}
		extras.IniDir = a.store.IniDir(a.profile.ID)
		extras.OverwriteDir = a.store.OverwriteDir(a.profile.ID)
	}
	a.mu.Unlock()

	if len(manifest.Mods) == 0 {
		return "", fmt.Errorf("this profile has no installed mods to export")
	}

	dest, err := wailsruntime.SaveFileDialog(a.ctx, wailsruntime.SaveDialogOptions{
		Title:           "Export modpack",
		DefaultFilename: sanitizeFileName(name) + ".smlpack",
		Filters:         []wailsruntime.FileFilter{{DisplayName: "Skyrim Mod Loader pack (*.smlpack)", Pattern: "*.smlpack"}},
	})
	if err != nil {
		return "", err
	}
	if dest == "" {
		return "", nil // cancelled
	}

	job := a.startProgress(name)
	if err := pack.Export(dest, manifest, modsDir, bgPath, extras, a.packProgress(job)); err != nil {
		job.Clear()
		return "", err
	}
	job.Done()
	return dest, nil
}

// ImportPack lets the user pick a .smlpack, extracts its mods into the mods dir
// (replacing same-named folders), restores their provenance records, and creates
// + switches to a profile matching the pack. Returns the pack name, or "" if
// cancelled.
func (a *App) ImportPack() (string, error) {
	src, err := wailsruntime.OpenFileDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title:   "Import modpack",
		Filters: []wailsruntime.FileFilter{{DisplayName: "Skyrim Mod Loader pack (*.smlpack)", Pattern: "*.smlpack"}},
	})
	if err != nil {
		return "", err
	}
	if src == "" {
		return "", nil // cancelled
	}

	// Peek at the manifest so we can route the pack's INIs/overwrite into the
	// destination profile's own dirs (keyed by the imported pack's id).
	head, err := pack.ReadManifest(src)
	if err != nil {
		return "", err
	}
	destID := store.ProfileIDFromName(head.Name)
	if destID == "" {
		destID = "imported"
	}

	a.mu.Lock()
	modsDir := a.cfg.ModsDir
	bgDir, extras := "", pack.Extras{}
	if a.store != nil {
		bgDir = a.store.BackgroundsDir()
		extras.IniDir = a.store.IniDir(destID)
		extras.OverwriteDir = a.store.OverwriteDir(destID)
	}
	a.mu.Unlock()

	job := a.startProgress("Importing modpack")
	manifest, _, err := pack.Extract(src, modsDir, bgDir, extras, a.packProgress(job))
	if err != nil {
		job.Clear()
		return "", err
	}

	// Restore provenance so imported mods stay update-checkable.
	if a.meta != nil {
		for _, e := range manifest.Mods {
			m := e.Meta
			if m.ID == "" {
				m.ID = e.ID
			}
			if m.Source == "" {
				m.Source = modmeta.SourceLocal
			}
			_ = a.meta.Save(m)
		}
	}

	// Build a profile from the manifest and make it active (same id the INIs /
	// overwrite were just extracted under).
	profID := destID
	prof := store.Profile{ID: profID, Name: manifest.Name}
	for _, e := range manifest.Mods {
		prof.Mods = append(prof.Mods, store.ModState{ID: e.ID, Enabled: e.Enabled})
	}
	for _, e := range manifest.RootMods {
		prof.RootMods = append(prof.RootMods, store.ModState{ID: e.ID, Enabled: e.Enabled})
	}
	prof.Plugins = manifest.Plugins
	prof.Background = manifest.Background

	a.mu.Lock()
	if a.store != nil {
		_ = a.store.SaveProfile(prof)
	}
	a.profile = prof
	a.cfg.ActiveProfile = profID
	if a.store != nil {
		_ = a.store.SaveConfig(a.cfg)
	}
	a.mu.Unlock()

	a.rescan()
	// Deploy the imported pack's root mods (ENB/ReShade) into the game root so the
	// pack is playable immediately, matching what a launch would do.
	if err := a.reconcileRoot(); err != nil {
		fmt.Fprintf(os.Stderr, "warning: root mods not reconciled after import: %v\n", err)
	}
	job.Done()
	return manifest.Name, nil
}

// buildManifestLocked snapshots the active profile into a pack manifest, pulling
// each mod's provenance from the metadata store. Caller must hold a.mu.
func (a *App) buildManifestLocked(name string) pack.Manifest {
	m := pack.Manifest{
		Name:       name,
		GameDomain: nexusGameDomain,
		Plugins:    append([]string(nil), a.profile.Plugins...),
		Background: a.profile.Background,
	}
	// Game-root mods (ENB/ReShade/preloaders) that still exist on disk, in priority
	// order — their files get bundled so the pack restores the same look.
	for _, ms := range a.profile.RootMods {
		if _, ok := a.rootScanned[ms.ID]; !ok {
			continue
		}
		m.RootMods = append(m.RootMods, pack.RootEntry{ID: ms.ID, Enabled: ms.Enabled})
	}
	for _, ms := range a.profile.Mods {
		if _, ok := a.scanned[ms.ID]; !ok {
			continue // not on disk; nothing to bundle
		}
		var meta modmeta.Meta
		if a.meta != nil {
			if mm, ok := a.meta.Load(ms.ID); ok {
				meta = mm
			}
		}
		if meta.ID == "" {
			meta = modmeta.Meta{ID: ms.ID, Name: ms.ID, Source: modmeta.SourceLocal}
		}
		m.Mods = append(m.Mods, pack.ModEntry{ID: ms.ID, Enabled: ms.Enabled, Meta: meta})
	}
	return m
}

// packProgress adapts pack.Progress to the shared "install-progress" event
// stream (throttled), so export/import reuse the existing progress card.
// packProgress adapts pack.Progress updates onto a job row (the job's own Emit
// handles throttling).
func (a *App) packProgress(job *progressHandle) pack.ProgressFunc {
	return func(p pack.Progress) {
		job.Emit(modinstall.Progress{Phase: p.Phase, Message: p.Message, Current: p.Current, Total: p.Total})
	}
}
