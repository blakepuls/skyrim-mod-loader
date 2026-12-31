package skse

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func find7z() string {
	for _, p := range []string{
		`C:\Program Files\7-Zip\7z.exe`,
		`C:\Program Files (x86)\7-Zip\7z.exe`,
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("7z"); err == nil {
		return p
	}
	return ""
}

// TestInstallExtractsAndStripsPrefix builds an SKSE-shaped .7z (wrapper folder
// containing the loader, runtime DLL, and a Data\Scripts file) and verifies
// Install lays it into the game folder with the wrapper folder stripped.
func TestInstallExtractsAndStripsPrefix(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows-only")
	}
	sevenZip := find7z()
	if sevenZip == "" {
		t.Skip("7-Zip not available to build the test fixture")
	}

	// Lay out a fake SKSE distribution under a wrapper folder.
	src := t.TempDir()
	root := filepath.Join(src, "skse64_2_02_06")
	mustWrite(t, filepath.Join(root, LoaderName), "loader")
	mustWrite(t, filepath.Join(root, "skse64_1_6_1170.dll"), "runtime")
	mustWrite(t, filepath.Join(root, "Data", "Scripts", "SKSE.pex"), "script")
	mustWrite(t, filepath.Join(root, "skse_readme.txt"), "readme")

	archive := filepath.Join(t.TempDir(), "skse.7z")
	// 7z a <archive> <root> — archives the wrapper folder itself.
	cmd := exec.Command(sevenZip, "a", "-bso0", "-bsp0", archive, root)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v\n%s", err, out)
	}

	game := t.TempDir()
	loader, err := Install(archive, game)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}

	wantLoader := filepath.Join(game, LoaderName)
	if loader != wantLoader {
		t.Fatalf("loader = %q, want %q", loader, wantLoader)
	}
	for _, rel := range []string{
		LoaderName,
		"skse64_1_6_1170.dll",
		filepath.Join("Data", "Scripts", "SKSE.pex"),
	} {
		if _, err := os.Stat(filepath.Join(game, rel)); err != nil {
			t.Errorf("expected %s in game folder: %v", rel, err)
		}
	}
	// The wrapper folder must NOT be reproduced inside the game dir.
	if _, err := os.Stat(filepath.Join(game, "skse64_2_02_06")); err == nil {
		t.Error("wrapper folder was not stripped")
	}
}

// TestInstallSplitRoutesRootAndData verifies InstallSplit sends the game-root
// files (loader, runtime DLL, readme) to the store and the Data\ payload (papyrus
// scripts) to the game's Data folder — the split that lets SKSE toggle per pack.
func TestInstallSplitRoutesRootAndData(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows-only")
	}
	sevenZip := find7z()
	if sevenZip == "" {
		t.Skip("7-Zip not available to build the test fixture")
	}

	src := t.TempDir()
	root := filepath.Join(src, "skse64_2_02_06")
	mustWrite(t, filepath.Join(root, LoaderName), "loader")
	mustWrite(t, filepath.Join(root, "skse64_1_6_1170.dll"), "runtime")
	mustWrite(t, filepath.Join(root, "Data", "Scripts", "SKSE.pex"), "script")
	mustWrite(t, filepath.Join(root, "skse_readme.txt"), "readme")

	archive := filepath.Join(t.TempDir(), "skse.7z")
	cmd := exec.Command(sevenZip, "a", "-bso0", "-bsp0", archive, root)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v\n%s", err, out)
	}

	store := t.TempDir()
	game := t.TempDir()
	if err := InstallSplit(archive, store, game); err != nil {
		t.Fatalf("InstallSplit: %v", err)
	}

	// Game-root files land in the store, not the game folder.
	for _, rel := range []string{LoaderName, "skse64_1_6_1170.dll", "skse_readme.txt"} {
		if !fileExistsT(filepath.Join(store, rel)) {
			t.Errorf("expected %s in store", rel)
		}
		if fileExistsT(filepath.Join(game, rel)) {
			t.Errorf("%s should NOT be in the game folder (it's per-pack managed)", rel)
		}
	}

	// Data scripts land in the game's Data folder, not the store.
	dataRel := filepath.Join("Data", "Scripts", "SKSE.pex")
	if !fileExistsT(filepath.Join(game, dataRel)) {
		t.Errorf("expected %s in game folder", dataRel)
	}
	if fileExistsT(filepath.Join(store, dataRel)) {
		t.Errorf("%s should NOT be in the store", dataRel)
	}
}

func fileExistsT(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestResolveBranch(t *testing.T) {
	// Offline: scraping will fail in CI, so this exercises the fallback table.
	se, err := Resolve("1.5.97.0")
	if err != nil {
		t.Fatal(err)
	}
	if se.Branch != "SE" {
		t.Errorf("1.5.97 → branch %q, want SE", se.Branch)
	}
	ae, err := Resolve("1.6.1170.0")
	if err != nil {
		t.Fatal(err)
	}
	if ae.Branch != "AE" {
		t.Errorf("1.6.1170 → branch %q, want AE", ae.Branch)
	}
	if ae.URL == "" || se.URL == "" {
		t.Error("resolve returned empty URL")
	}
}
