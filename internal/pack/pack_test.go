package pack

import (
	"os"
	"path/filepath"
	"testing"

	"skyrim-mod-loader/internal/modmeta"
)

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestExportImportRoundTrip(t *testing.T) {
	srcMods := t.TempDir()
	writeFile(t, filepath.Join(srcMods, "SMIM", "meshes", "x.nif"), "nif-data")
	writeFile(t, filepath.Join(srcMods, "SMIM", "SMIM.esp"), "esp")
	writeFile(t, filepath.Join(srcMods, "SkyUI", "interface", "skyui.swf"), "swf")

	m := Manifest{
		Name:    "My Pack",
		Plugins: []string{"SMIM.esp"},
		Mods: []ModEntry{
			{ID: "SMIM", Enabled: true, Meta: modmeta.Meta{ID: "SMIM", Source: modmeta.SourceNexus, ModID: 659, FileID: 1}},
			{ID: "SkyUI", Enabled: false, Meta: modmeta.Meta{ID: "SkyUI", Source: modmeta.SourceLocal}},
		},
	}

	dest := filepath.Join(t.TempDir(), "out.smlpack")
	if err := Export(dest, m, srcMods, "", Extras{}, nil); err != nil {
		t.Fatal(err)
	}

	// Manifest preview reads back.
	pm, err := ReadManifest(dest)
	if err != nil {
		t.Fatal(err)
	}
	if pm.Schema != SchemaVersion || pm.Name != "My Pack" || len(pm.Mods) != 2 {
		t.Fatalf("manifest mismatch: %+v", pm)
	}
	if pm.Mods[0].Meta.ModID != 659 {
		t.Errorf("provenance not preserved: %+v", pm.Mods[0].Meta)
	}

	// Extract into a fresh mods dir and verify files + order/enabled.
	dstMods := t.TempDir()
	got, ids, err := Extract(dest, dstMods, "", Extras{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 {
		t.Errorf("expected 2 ids, got %v", ids)
	}
	if got.Mods[0].ID != "SMIM" || !got.Mods[0].Enabled || got.Mods[1].Enabled {
		t.Errorf("order/enabled not preserved: %+v", got.Mods)
	}
	data, err := os.ReadFile(filepath.Join(dstMods, "SMIM", "meshes", "x.nif"))
	if err != nil || string(data) != "nif-data" {
		t.Errorf("extracted file wrong: %q err=%v", data, err)
	}
}

func TestExportSkipsMissingMods(t *testing.T) {
	srcMods := t.TempDir()
	writeFile(t, filepath.Join(srcMods, "Real", "a.txt"), "x")

	m := Manifest{
		Name: "P",
		Mods: []ModEntry{
			{ID: "Real", Enabled: true},
			{ID: "Ghost", Enabled: true}, // no folder on disk
		},
	}
	dest := filepath.Join(t.TempDir(), "p.smlpack")
	if err := Export(dest, m, srcMods, "", Extras{}, nil); err != nil {
		t.Fatal(err)
	}
	pm, err := ReadManifest(dest)
	if err != nil {
		t.Fatal(err)
	}
	if len(pm.Mods) != 1 || pm.Mods[0].ID != "Real" {
		t.Errorf("expected only the on-disk mod, got %+v", pm.Mods)
	}
}

func TestExportImportRootModsAndBackground(t *testing.T) {
	srcMods := t.TempDir()
	writeFile(t, filepath.Join(srcMods, "SMIM", "SMIM.esp"), "esp")
	// A game-root mod (e.g. an ENB preset) lives under .root\<id>.
	writeFile(t, filepath.Join(srcMods, ".root", "MyENB", "enbseries.ini"), "[ENB]")
	writeFile(t, filepath.Join(srcMods, ".root", "MyENB", "enbseries", "effect.fx"), "fx")
	// The background image lives outside modsDir, in the backgrounds dir.
	bgDir := t.TempDir()
	writeFile(t, filepath.Join(bgDir, "mypack.jpg"), "jpeg-bytes")

	m := Manifest{
		Name:       "Visual Pack",
		Mods:       []ModEntry{{ID: "SMIM", Enabled: true}},
		RootMods:   []RootEntry{{ID: "MyENB", Enabled: true}},
		Background: "mypack.jpg",
	}

	dest := filepath.Join(t.TempDir(), "visual.smlpack")
	if err := Export(dest, m, srcMods, filepath.Join(bgDir, "mypack.jpg"), Extras{}, nil); err != nil {
		t.Fatal(err)
	}

	dstMods := t.TempDir()
	dstBg := t.TempDir()
	got, _, err := Extract(dest, dstMods, dstBg, Extras{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.RootMods) != 1 || got.RootMods[0].ID != "MyENB" || !got.RootMods[0].Enabled {
		t.Errorf("root mod not preserved: %+v", got.RootMods)
	}
	if got.Background != "mypack.jpg" {
		t.Errorf("background not preserved: %q", got.Background)
	}
	if data, err := os.ReadFile(filepath.Join(dstMods, ".root", "MyENB", "enbseries", "effect.fx")); err != nil || string(data) != "fx" {
		t.Errorf("root mod file wrong: %q err=%v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(dstBg, "mypack.jpg")); err != nil || string(data) != "jpeg-bytes" {
		t.Errorf("background file wrong: %q err=%v", data, err)
	}
}

func TestExportImportIniAndOverwrite(t *testing.T) {
	srcMods := t.TempDir()
	writeFile(t, filepath.Join(srcMods, "SMIM", "SMIM.esp"), "esp")

	// The pack's tuned INIs and its overwrite folder (e.g. DynDOLOD output).
	iniDir := t.TempDir()
	writeFile(t, filepath.Join(iniDir, "Skyrim.ini"), "[General]\nuGridsToLoad=5\n")
	writeFile(t, filepath.Join(iniDir, "SkyrimPrefs.ini"), "[Display]\niSize W=1920\n")
	owDir := t.TempDir()
	writeFile(t, filepath.Join(owDir, "meshes", "dyndolod", "lod.nif"), "lod")

	m := Manifest{Name: "Complete Pack", Mods: []ModEntry{{ID: "SMIM", Enabled: true}}}
	dest := filepath.Join(t.TempDir(), "complete.smlpack")
	if err := Export(dest, m, srcMods, "", Extras{IniDir: iniDir, OverwriteDir: owDir}, nil); err != nil {
		t.Fatal(err)
	}

	dstMods, dstIni, dstOw := t.TempDir(), t.TempDir(), t.TempDir()
	if _, _, err := Extract(dest, dstMods, "", Extras{IniDir: dstIni, OverwriteDir: dstOw}, nil); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dstIni, "Skyrim.ini")); err != nil || string(data) != "[General]\nuGridsToLoad=5\n" {
		t.Errorf("Skyrim.ini not restored: %q err=%v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(dstOw, "meshes", "dyndolod", "lod.nif")); err != nil || string(data) != "lod" {
		t.Errorf("overwrite file not restored: %q err=%v", data, err)
	}
}

func TestReadManifestRejectsNonPack(t *testing.T) {
	p := filepath.Join(t.TempDir(), "notpack.smlpack")
	writeFile(t, p, "not a zip")
	if _, err := ReadManifest(p); err == nil {
		t.Error("expected error for non-zip file")
	}
}
