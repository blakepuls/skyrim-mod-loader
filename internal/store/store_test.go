package store

import (
	"os"
	"path/filepath"
	"testing"
)

// newInstance opens a store rooted at a fresh temp instance, isolated from the
// real home/APPDATA.
func newInstance(t *testing.T) *Store {
	t.Helper()
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("SML_INSTANCE", t.TempDir())
	st, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return st
}

func TestInstanceLayout(t *testing.T) {
	st := newInstance(t)

	if got := st.Root(); got != filepath.Join(st.InstanceRoot(), dotSml) {
		t.Errorf("Root = %q, want <instance>\\%s", got, dotSml)
	}
	if got := st.ModsDir(); got != filepath.Join(st.InstanceRoot(), "mods") {
		t.Errorf("ModsDir = %q, want <instance>\\mods", got)
	}
	for _, dir := range []string{st.Root(), st.ModsDir(), filepath.Join(st.Root(), "profiles")} {
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			t.Errorf("expected dir %q to exist: err=%v", dir, err)
		}
	}

	// A fresh config defaults its mods dir into the instance.
	if cfg := st.LoadConfig(); cfg.ModsDir != st.ModsDir() {
		t.Errorf("default ModsDir = %q, want %q", cfg.ModsDir, st.ModsDir())
	}
}

func TestLegacyAppStateMigration(t *testing.T) {
	appData := t.TempDir()
	t.Setenv("APPDATA", appData)
	instance := t.TempDir()
	t.Setenv("SML_INSTANCE", instance)

	// Seed a pre-instance store directly under %APPDATA%\SkyrimModLoader.
	legacy := filepath.Join(appData, "SkyrimModLoader")
	if err := os.MkdirAll(filepath.Join(legacy, "profiles"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(`{"gamePath":"X"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "profiles", "default.json"), []byte(`{"id":"default"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// Legacy state moved into <instance>\.sml; legacy copies gone.
	if !fileExists(filepath.Join(st.Root(), "config.json")) {
		t.Error("config.json not migrated into instance")
	}
	if !fileExists(filepath.Join(st.Root(), "profiles", "default.json")) {
		t.Error("profiles not migrated into instance")
	}
	if fileExists(filepath.Join(legacy, "config.json")) {
		t.Error("legacy config.json should have been moved, not copied")
	}
	if got := st.LoadConfig().GamePath; got != "X" {
		t.Errorf("migrated config not readable: GamePath=%q", got)
	}
}

func TestInstancePointer(t *testing.T) {
	appData := t.TempDir()
	t.Setenv("APPDATA", appData)
	// No SML_INSTANCE override: resolution should follow the pointer file.
	t.Setenv("SML_INSTANCE", "")
	dest := t.TempDir()
	if err := SetInstancePointer(dest); err != nil {
		t.Fatalf("SetInstancePointer: %v", err)
	}
	st, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if !equalDir(st.InstanceRoot(), dest) {
		t.Errorf("instance = %q, want pointer target %q", st.InstanceRoot(), dest)
	}
}

func equalDir(a, b string) bool { return sameDir(a, b) }
