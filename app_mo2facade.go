package main

import (
	"fmt"
	"os"
)

// The instance IS a real Mod Organizer 2 instance now: profiles are stored as
// modlist.txt / plugins.txt under <instance>\profiles\<id>, mods live at
// <instance>\mods, and <instance>\ModOrganizer.ini ties them together. So
// MO2-aware tools (PGPatcher's Conflict Resolution → Mod Organizer 2, DynDOLOD,
// xEdit, LOOT) read the real load order directly — there's no synthesized
// facade to keep in sync.

// writeInstanceManifestLocked (re)writes <instance>\ModOrganizer.ini from the
// current config + active profile. Caller holds a.mu.
func (a *App) writeInstanceManifestLocked() error {
	if a.store == nil {
		return fmt.Errorf("storage unavailable")
	}
	return a.store.WriteInstanceManifest(a.cfg.GamePath, a.cfg.ModsDir, a.cfg.ActiveProfile, "", "")
}

// writeInstanceManifest is the unlocked convenience wrapper.
func (a *App) writeInstanceManifest() {
	a.mu.Lock()
	err := a.writeInstanceManifestLocked()
	a.mu.Unlock()
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: write ModOrganizer.ini: %v\n", err)
	}
}

// GenerateMO2Instance ensures ModOrganizer.ini is current and returns the
// instance path — what you point an MO2-aware tool's "instance location" at.
func (a *App) GenerateMO2Instance() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return "", fmt.Errorf("storage unavailable")
	}
	if a.cfg.ModsDir == "" {
		return "", fmt.Errorf("set your mods folder in Settings first")
	}
	if err := a.writeInstanceManifestLocked(); err != nil {
		return "", a.setVfsError(err)
	}
	return a.store.InstanceRoot(), nil
}

// refreshMO2Instance refreshes ModOrganizer.ini best-effort before launching an
// MO2-aware tool so its view is never stale.
func (a *App) refreshMO2Instance() error {
	_, err := a.GenerateMO2Instance()
	return err
}
