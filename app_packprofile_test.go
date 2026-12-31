package main

import (
	"testing"

	"skyrim-mod-loader/internal/store"
)

// TestCreateProfileBlankVsClone verifies a blank pack starts empty while a
// non-blank pack clones the current pack's mod/root/plugin state.
func TestCreateProfileBlankVsClone(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("SML_INSTANCE", t.TempDir())
	st, err := store.New()
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}

	a := NewApp()
	a.store = st
	a.profile = store.Profile{
		ID:       "default",
		Name:     "Default",
		Mods:     []store.ModState{{ID: "modA", Enabled: true}, {ID: "modB"}},
		Plugins:  []string{"modA.esp"},
		RootMods: []store.ModState{{ID: "skse", Enabled: true}},
	}

	clone, err := a.CreateProfile("Clone Pack", false)
	if err != nil {
		t.Fatalf("CreateProfile clone: %v", err)
	}
	cp := st.LoadProfile(clone.ID)
	if len(cp.Mods) != 2 || len(cp.RootMods) != 1 || len(cp.Plugins) != 1 {
		t.Fatalf("clone should copy state, got mods=%d root=%d plugins=%d", len(cp.Mods), len(cp.RootMods), len(cp.Plugins))
	}

	blank, err := a.CreateProfile("Blank Pack", true)
	if err != nil {
		t.Fatalf("CreateProfile blank: %v", err)
	}
	bp := st.LoadProfile(blank.ID)
	if len(bp.Mods) != 0 || len(bp.RootMods) != 0 || len(bp.Plugins) != 0 {
		t.Fatalf("blank should be empty, got mods=%d root=%d plugins=%d", len(bp.Mods), len(bp.RootMods), len(bp.Plugins))
	}
}

// TestPackIniStoreAndSeeding verifies a pack's INI round-trips through its store
// folder and that a pack with no INI of its own falls back to the default baseline.
func TestPackIniStoreAndSeeding(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("SML_INSTANCE", t.TempDir())
	st, err := store.New()
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	a := NewApp()
	a.store = st

	// A pack with its own INI gets exactly that back.
	want := iniFiles{skyrim: "[General]\nuGridsToLoad=5\n", prefs: "[Display]\niSize W=1920\n"}
	if err := a.savePackIni("p1", want); err != nil {
		t.Fatalf("savePackIni: %v", err)
	}
	if got := a.packIniStored("p1"); got != want {
		t.Fatalf("packIniStored = %+v, want %+v", got, want)
	}

	// A pack with no INI of its own falls back to the default baseline.
	base := iniFiles{skyrim: "[General]\nbaseline=1\n"}
	if err := writeIniDir(st.DefaultIniDir(), base); err != nil {
		t.Fatalf("writeIniDir default: %v", err)
	}
	got := a.packIniSeeded("p2")
	if got.skyrim != base.skyrim {
		t.Fatalf("seeded skyrim = %q, want baseline %q", got.skyrim, base.skyrim)
	}
}
