package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProfileMO2RoundTrip(t *testing.T) {
	st := newInstance(t)

	p := Profile{
		ID:   "mypack",
		Name: "My Pack",
		Mods: []ModState{
			{ID: "SMIM", Enabled: true},
			{ID: "SkyUI", Enabled: true},
			{ID: "DisabledMod", Enabled: false},
		},
		Plugins:    []string{"Skyrim.esm", "SMIM.esp", "SkyUI.esp"},
		RootMods:   []ModState{{ID: "ENB", Enabled: true}, {ID: "skse", Enabled: false}},
		Background: "bg.jpg",
		LastMode:   "dev",
	}
	if err := st.SaveProfile(p); err != nil {
		t.Fatalf("SaveProfile: %v", err)
	}

	// Files land in a real MO2 profile directory.
	dir := st.ProfileDir("mypack")
	if !fileExists(filepath.Join(dir, modlistName)) || !fileExists(filepath.Join(dir, pluginsName)) {
		t.Fatalf("expected modlist.txt + plugins.txt in %s", dir)
	}

	got := st.LoadProfile("mypack")
	if got.Name != p.Name || got.LastMode != p.LastMode || got.Background != p.Background {
		t.Errorf("sidecar fields lost: %+v", got)
	}
	if len(got.Mods) != 3 || got.Mods[0].ID != "SMIM" || !got.Mods[0].Enabled || got.Mods[2].Enabled {
		t.Errorf("mods round-trip wrong: %+v", got.Mods)
	}
	if len(got.Plugins) != 3 || got.Plugins[1] != "SMIM.esp" {
		t.Errorf("plugins round-trip wrong: %+v", got.Plugins)
	}
	if len(got.RootMods) != 2 || got.RootMods[0].ID != "ENB" || got.RootMods[1].Enabled {
		t.Errorf("rootMods round-trip wrong: %+v", got.RootMods)
	}

	// modlist.txt is winner-first with +/- prefixes (MO2 format), under MO2's header.
	data, _ := os.ReadFile(filepath.Join(dir, modlistName))
	if want := mo2Header + "+SMIM\n+SkyUI\n-DisabledMod\n"; string(data) != want {
		t.Errorf("modlist.txt = %q, want %q", data, want)
	}
	// loadorder.txt carries the plugin order without markers.
	if lo, _ := os.ReadFile(filepath.Join(dir, loadorderName)); string(lo) != mo2Header+"Skyrim.esm\nSMIM.esp\nSkyUI.esp\n" {
		t.Errorf("loadorder.txt = %q", lo)
	}
}

func TestLegacyJSONProfileFallback(t *testing.T) {
	st := newInstance(t)

	// A pre-instance JSON profile under <.sml>\profiles\<id>.json.
	legacy := filepath.Join(st.Root(), "profiles")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	js := `{"id":"old","name":"Old Pack","mods":[{"id":"A","enabled":true}],"plugins":["A.esp"]}`
	if err := os.WriteFile(filepath.Join(legacy, "old.json"), []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}

	got := st.LoadProfile("old")
	if got.Name != "Old Pack" || len(got.Mods) != 1 || got.Mods[0].ID != "A" {
		t.Fatalf("legacy JSON not read: %+v", got)
	}

	// Saving rewrites it in MO2 format.
	if err := st.SaveProfile(got); err != nil {
		t.Fatalf("SaveProfile: %v", err)
	}
	if !fileExists(filepath.Join(st.ProfileDir("old"), modlistName)) {
		t.Error("legacy profile not converted to MO2 format on save")
	}

	// And it shows up exactly once in ListProfiles (not double-counted).
	n := 0
	for _, pr := range st.ListProfiles() {
		if pr.ID == "old" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("ListProfiles counted 'old' %d times, want 1", n)
	}
}
