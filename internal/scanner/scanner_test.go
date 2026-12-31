package scanner_test

import (
	"os"
	"path/filepath"
	"testing"

	"skyrim-mod-loader/internal/scanner"
	"skyrim-mod-loader/internal/vfs"
)

func writeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanAndBuildMap(t *testing.T) {
	modsDir := t.TempDir()

	// Mod A: texture + plugin
	writeFile(t, filepath.Join(modsDir, "ModA", "textures", "sky.dds"))
	writeFile(t, filepath.Join(modsDir, "ModA", "SkyUI_SE.esp"))
	// Mod B: conflicting texture + unique mesh
	writeFile(t, filepath.Join(modsDir, "ModB", "textures", "sky.dds"))
	writeFile(t, filepath.Join(modsDir, "ModB", "meshes", "chair.nif"))

	mods, err := scanner.Scan(modsDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 2 {
		t.Fatalf("expected 2 mods, got %d", len(mods))
	}
	if mods[0].ID != "ModA" || len(mods[0].Files) != 2 {
		t.Fatalf("ModA scan wrong: %+v", mods[0])
	}
	if got := mods[0].Plugins(); len(got) != 1 || got[0] != "SkyUI_SE.esp" {
		t.Fatalf("ModA plugins wrong: %v", got)
	}

	// Priority: ModB (0) beats ModA (1)
	inputs := []vfs.ModInput{
		{ID: "ModB", Path: mods[1].Path, Priority: 0, Enabled: true},
		{ID: "ModA", Path: mods[0].Path, Priority: 1, Enabled: true},
	}
	m, err := vfs.BuildMap(`C:\game\Data`, inputs)
	if err != nil {
		t.Fatal(err)
	}
	// sky.dds must resolve to ModB's copy
	found := false
	for _, f := range m.Files {
		if f.VirtualPath == `textures\sky.dds` {
			found = true
			if filepath.Dir(filepath.Dir(f.RealPath)) != mods[1].Path {
				t.Fatalf("conflict winner wrong: %s", f.RealPath)
			}
		}
	}
	if !found {
		t.Fatal("textures\\sky.dds missing from map")
	}
	// 3 unique virtual paths: sky.dds, chair.nif, SkyUI_SE.esp
	if len(m.Files) != 3 {
		t.Fatalf("expected 3 map entries, got %d", len(m.Files))
	}
}

func TestArchives(t *testing.T) {
	modsDir := t.TempDir()
	// Root-level BSAs are returned; nested ones and non-archives are not.
	writeFile(t, filepath.Join(modsDir, "Mod", "Foo - Main.bsa"))
	writeFile(t, filepath.Join(modsDir, "Mod", "Foo - Textures.bsa"))
	writeFile(t, filepath.Join(modsDir, "Mod", "Foo.esp"))
	writeFile(t, filepath.Join(modsDir, "Mod", "textures", "nested.bsa"))

	mods, err := scanner.Scan(modsDir)
	if err != nil {
		t.Fatal(err)
	}
	got := mods[0].Archives()
	if len(got) != 2 {
		t.Fatalf("expected 2 root BSAs, got %v", got)
	}
	for _, want := range []string{"Foo - Main.bsa", "Foo - Textures.bsa"} {
		found := false
		for _, g := range got {
			if g == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing %q in %v", want, got)
		}
	}
}
