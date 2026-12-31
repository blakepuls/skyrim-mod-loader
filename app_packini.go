package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// Per-pack INI lifecycle.
//
// Each pack carries its own Skyrim.ini / SkyrimPrefs.ini under the store's
// inis\<id>\ folder. The game's Documents INIs are treated as a deployment
// target owned by the active pack — exactly like the game folder is owned by
// the active pack's root mods: deployed on switch/launch (persistent), edits
// synced back on game close, and the user's true original preserved once via a
// .pre-loader.bak so a full restore is always possible.

// packIniStored reads a pack's own stored INIs (empty strings if absent).
func (a *App) packIniStored(id string) iniFiles {
	a.mu.Lock()
	st := a.store
	a.mu.Unlock()
	if st == nil || id == "" {
		return iniFiles{}
	}
	dir := st.IniDir(id)
	return iniFiles{
		skyrim: readFileOrEmpty(filepath.Join(dir, iniSkyrim)),
		prefs:  readFileOrEmpty(filepath.Join(dir, iniPrefs)),
	}
}

// packIniSeeded resolves a pack's INIs with fallbacks: the pack's own copy, then
// the captured default baseline, then whatever is live in Documents. Used by the
// editor and by deployment so a freshly-created blank pack still boots.
func (a *App) packIniSeeded(id string) iniFiles {
	a.mu.Lock()
	st := a.store
	a.mu.Unlock()

	f := a.packIniStored(id)
	if st != nil {
		def := st.DefaultIniDir()
		if f.skyrim == "" {
			f.skyrim = readFileOrEmpty(filepath.Join(def, iniSkyrim))
		}
		if f.prefs == "" {
			f.prefs = readFileOrEmpty(filepath.Join(def, iniPrefs))
		}
	}
	if f.skyrim == "" && f.prefs == "" {
		f = loadIniFiles() // last resort: the live Documents INIs
	}
	return f
}

// savePackIni writes a pack's INIs into its store folder (only non-empty files).
func (a *App) savePackIni(id string, f iniFiles) error {
	a.mu.Lock()
	st := a.store
	a.mu.Unlock()
	if st == nil || id == "" {
		return fmt.Errorf("storage unavailable")
	}
	return writeIniDir(st.IniDir(id), f)
}

// deployPackIni copies the active pack's stored INIs into the game's Documents
// folder so the next launch (ours or external) uses that pack's settings. The
// user's pre-loader original is backed up once. No-op for empty content so we
// never blank out a working INI.
func (a *App) deployPackIni(id string) {
	f := a.packIniSeeded(id)
	for _, item := range []struct{ name, content string }{
		{iniSkyrim, f.skyrim},
		{iniPrefs, f.prefs},
	} {
		if item.content == "" {
			continue
		}
		if err := writeGameIni(item.name, item.content); err != nil {
			fmt.Fprintf(os.Stderr, "warning: deploy %s for pack %q: %v\n", item.name, id, err)
		}
	}
}

// syncPackIniBack captures the live Documents INIs back into the pack's store,
// so settings changed in-game or via the launcher persist to that pack. Called
// before switching away and on game close.
func (a *App) syncPackIniBack(id string) {
	if id == "" {
		return
	}
	cur := loadIniFiles()
	if cur.skyrim == "" && cur.prefs == "" {
		return
	}
	if err := a.savePackIni(id, cur); err != nil {
		fmt.Fprintf(os.Stderr, "warning: sync INI back to pack %q: %v\n", id, err)
	}
}

// seedPackIniIfNeeded runs once: it snapshots the user's current Documents INIs
// into the default baseline (used to seed future blank packs) and into the
// active pack's store, so existing setups keep their settings.
func (a *App) seedPackIniIfNeeded() {
	a.mu.Lock()
	st := a.store
	id := a.cfg.ActiveProfile
	a.mu.Unlock()
	if st == nil {
		return
	}
	if fileExists(filepath.Join(st.DefaultIniDir(), iniSkyrim)) {
		return // already seeded
	}
	cur := loadIniFiles()
	if cur.skyrim == "" && cur.prefs == "" {
		return // nothing to capture yet
	}
	if err := writeIniDir(st.DefaultIniDir(), cur); err != nil {
		fmt.Fprintf(os.Stderr, "warning: seed default INI baseline: %v\n", err)
	}
	if id != "" {
		if err := writeIniDir(st.IniDir(id), cur); err != nil {
			fmt.Fprintf(os.Stderr, "warning: seed INI for pack %q: %v\n", id, err)
		}
	}
}

// writeIniDir writes the non-empty INIs of f into dir as Skyrim.ini/SkyrimPrefs.ini.
func writeIniDir(dir string, f iniFiles) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, item := range []struct{ name, content string }{
		{iniSkyrim, f.skyrim},
		{iniPrefs, f.prefs},
	} {
		if item.content == "" {
			continue
		}
		if err := writeFileAtomic(filepath.Join(dir, item.name), []byte(item.content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// iniEverDeployed reports whether the loader has ever deployed a pack INI into
// the Documents folder — true once writeGameIni has taken its one-time backup of
// the user's original Skyrim.ini. Until then Documents holds the pristine vanilla
// INI, which we must not clobber.
func iniEverDeployed() bool {
	p := gameIniPath(iniSkyrim)
	return p != "" && fileExists(p+".pre-loader.bak")
}

func readFileOrEmpty(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}
