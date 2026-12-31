package store

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLegacyModmetaRecovery covers the case where an instance already exists
// (so the bulk app-state migration is skipped) but the pre-instance provenance
// records are still stranded under %APPDATA%\SkyrimModLoader\mods.
func TestLegacyModmetaRecovery(t *testing.T) {
	appData := t.TempDir()
	t.Setenv("APPDATA", appData)
	instance := t.TempDir()
	t.Setenv("SML_INSTANCE", instance)

	// Stranded legacy provenance.
	legacyMods := filepath.Join(appData, "SkyrimModLoader", "mods")
	if err := os.MkdirAll(legacyMods, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyMods, "SMIM.json"), []byte(`{"id":"SMIM","modId":659}`), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	moved := filepath.Join(st.Root(), "mods", "SMIM.json")
	if !fileExists(moved) {
		t.Fatalf("provenance not recovered into instance at %s", moved)
	}
	if fileExists(filepath.Join(legacyMods, "SMIM.json")) {
		t.Error("legacy provenance should have moved, not copied")
	}
}
