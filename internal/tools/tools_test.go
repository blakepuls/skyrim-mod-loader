package tools

import (
	"os"
	"path/filepath"
	"testing"
)

func TestClassify(t *testing.T) {
	cases := map[string]string{
		`C:\LOOT\LOOT.exe`:                  "loot",
		`D:\Tools\SSEEdit\SSEEdit.exe`:      "xedit",
		`E:\tools\xedit\xTESEdit64.exe`:     "xedit", // newer unified xEdit naming
		`D:\DynDOLOD\DynDOLODx64.exe`:       "dyndolod",
		`D:\mods\CalienteTools\BodySlide x64.exe`: "bodyslide",
		`C:\Games\random.exe`:               "",
	}
	for exe, wantKind := range cases {
		kt, ok := Classify(exe)
		if wantKind == "" {
			if ok {
				t.Errorf("Classify(%q) = %q, want no match", exe, kt.Kind)
			}
			continue
		}
		if !ok || kt.Kind != wantKind {
			t.Errorf("Classify(%q) = (%q, %v), want kind %q", exe, kt.Kind, ok, wantKind)
		}
	}
}

func TestXEditLaunchesInSSEMode(t *testing.T) {
	kt, ok := Classify(`E:\tools\xedit\xTESEdit64.exe`)
	if !ok {
		t.Fatal("Classify did not recognize xTESEdit64.exe as a known tool")
	}
	if kt.Args != "-sse" {
		t.Errorf("xedit default Args = %q, want %q (unified xEdit needs a game mode to skip its picker)", kt.Args, "-sse")
	}
}

func TestEnsureXEditGameMode(t *testing.T) {
	cases := []struct {
		name, kind, args, want string
	}{
		{"empty heals to -sse", "xedit", "", "-sse"},
		{"prepends to user args", "xedit", "-quickautoclean -autoload", "-sse -quickautoclean -autoload"},
		{"already has -sse", "xedit", "-sse", "-sse"},
		{"respects explicit -tes5vr", "xedit", "-tes5vr", "-tes5vr"},
		{"game mode mid-args left alone", "xedit", "-autoload -sse", "-autoload -sse"},
		{"case-insensitive match", "xedit", "-SSE", "-SSE"},
		{"non-xedit untouched", "loot", "", ""},
		{"non-xedit args untouched", "dyndolod", "-foo", "-foo"},
	}
	for _, c := range cases {
		if got := EnsureXEditGameMode(c.kind, c.args); got != c.want {
			t.Errorf("%s: EnsureXEditGameMode(%q, %q) = %q, want %q", c.name, c.kind, c.args, got, c.want)
		}
	}
}

func TestDetectFindsKnownToolAndSkipsAssets(t *testing.T) {
	root := t.TempDir()
	// A known tool nested a couple levels down.
	lootDir := filepath.Join(root, "LOOT")
	mustMkdir(t, lootDir)
	mustWrite(t, filepath.Join(lootDir, "LOOT.exe"))

	// An exe buried in an asset dir we should prune.
	meshDir := filepath.Join(root, "meshes", "deep")
	mustMkdir(t, meshDir)
	mustWrite(t, filepath.Join(meshDir, "LOOT.exe"))

	found := Detect(root)
	var loots []Tool
	for _, f := range found {
		if f.Kind == "loot" {
			loots = append(loots, f)
		}
	}
	if len(loots) != 1 {
		t.Fatalf("expected exactly 1 LOOT (asset tree pruned), got %d: %+v", len(loots), found)
	}
	if !loots[0].UseVfs {
		t.Errorf("LOOT should default to UseVfs=true")
	}
	if filepath.Dir(loots[0].Exe) != lootDir {
		t.Errorf("found LOOT at %q, want under %q", loots[0].Exe, lootDir)
	}
}

func TestDetectDedupesSamePath(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "LOOT.exe"))
	// Passing the same root twice must not yield duplicates.
	found := Detect(root, root)
	count := 0
	for _, f := range found {
		if f.Kind == "loot" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected 1 LOOT after dedupe, got %d", count)
	}
}

func mustMkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustWrite(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
}
