package modinstall

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// make7z writes files into a temp source tree and packs them into a real .7z
// using the system 7-Zip, returning the archive path. Skips the test if 7z is
// not installed.
func make7z(t *testing.T, files map[string]string) string {
	t.Helper()
	sz := sevenZipPath()
	if sz == "" {
		t.Skip("7z.exe not available")
	}
	src := t.TempDir()
	for name, content := range files {
		p := filepath.Join(src, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	archive := filepath.Join(t.TempDir(), "mod.7z")
	// Pack the *contents* of src (the trailing /* analogue) so entries are at the
	// archive root, matching how real mods are laid out.
	cmd := exec.Command(sz, "a", "-t7z", archive, filepath.Join(src, "*"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("7z a failed: %v\n%s", err, out)
	}
	return archive
}

func TestIsSupportedArchive(t *testing.T) {
	for _, ext := range []string{".zip", ".ZIP", ".7z", ".7Z"} {
		if !IsSupportedArchive("mod" + ext) {
			t.Errorf("%s should be supported", ext)
		}
	}
	for _, ext := range []string{".txt", ".esp", ".tar"} {
		if IsSupportedArchive("mod" + ext) {
			t.Errorf("%s should not be supported", ext)
		}
	}
	// .rar is supported only when system 7-Zip is available (the lone decoder
	// here that can read RAR).
	if got, want := IsSupportedArchive("mod.rar"), sevenZipPath() != ""; got != want {
		t.Errorf("IsSupportedArchive(.rar) = %v, want %v (7z present: %v)", got, want, sevenZipPath() != "")
	}
}

func TestNativeInspectSimple7z(t *testing.T) {
	archive := make7z(t, map[string]string{
		"SkyUI/SkyUI_SE.esp": "esp",
		"SkyUI/readme.txt":   "hi",
	})
	insp, err := Inspect(archive)
	if err != nil {
		t.Fatal(err)
	}
	if insp.Kind != KindSimple {
		t.Fatalf("kind = %q, want simple", insp.Kind)
	}
}

func TestNativeInstallSimple7z(t *testing.T) {
	archive := make7z(t, map[string]string{
		"SkyUI/SkyUI_SE.esp": "esp",
		"SkyUI/SkyUI_SE.bsa": "bsa",
		"SkyUI/readme.txt":   "hi",
	})
	mods := t.TempDir()
	modDir, err := InstallSimple(archive, mods, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"SkyUI_SE.esp", "SkyUI_SE.bsa", "readme.txt"} {
		if !exists(filepath.Join(modDir, rel)) {
			t.Errorf("missing %s", rel)
		}
	}
	if exists(filepath.Join(modDir, "SkyUI")) {
		t.Error("wrapper folder not stripped")
	}
}

func TestNativeInspectFomod7z(t *testing.T) {
	archive := make7z(t, map[string]string{
		"fomod/ModuleConfig.xml": moduleConfig,
		"core/textures/core.dds": "core",
		"optA/textures/a.dds":    "a",
		"optB/textures/b.dds":    "b",
		"cond/extra.txt":         "extra",
	})
	insp, err := Inspect(archive)
	if err != nil {
		t.Fatal(err)
	}
	if insp.Kind != KindFomod {
		t.Fatalf("kind = %q, want fomod", insp.Kind)
	}
	if insp.Fomod.ModuleName != "Test Mod" {
		t.Errorf("moduleName = %q", insp.Fomod.ModuleName)
	}
}

func TestNativeInstallFomod7z(t *testing.T) {
	archive := make7z(t, map[string]string{
		"fomod/ModuleConfig.xml": moduleConfig,
		"core/textures/core.dds": "core",
		"optA/textures/a.dds":    "a",
		"optB/textures/b.dds":    "b",
		"cond/extra.txt":         "extra",
	})
	mods := t.TempDir()

	insp, _ := Inspect(archive)
	optA := insp.Fomod.Steps[0].Groups[0].Plugins[0].ID // "0/0/0"

	modDir, err := InstallFomod(archive, mods, []string{optA}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{
		filepath.Join("textures", "core.dds"),
		filepath.Join("textures", "a.dds"),
		"extra.txt",
	} {
		if !exists(filepath.Join(modDir, rel)) {
			t.Errorf("expected %s installed", rel)
		}
	}
	if exists(filepath.Join(modDir, "textures", "b.dds")) {
		t.Error("Option B files should not be installed when A is selected")
	}
}

// TestPureGoFallback forces the pure-Go path (as if 7z were not installed) and
// confirms inspect + install still work. Without this, on a machine with 7z the
// fallback path would never be exercised.
func TestPureGoFallback(t *testing.T) {
	sevenZipPath()      // ensure the Once fired with real detection
	orig := sevenZipLoc // real path (or "")
	sevenZipLoc = ""    // pretend 7z is absent
	defer func() { sevenZipLoc = orig }()

	zipPath := fomodZip(t)
	insp, err := Inspect(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	if insp.Kind != KindFomod {
		t.Fatalf("kind = %q, want fomod", insp.Kind)
	}
	mods := t.TempDir()
	optA := insp.Fomod.Steps[0].Groups[0].Plugins[0].ID
	modDir, err := InstallFomod(zipPath, mods, []string{optA}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(modDir, "textures", "core.dds")) {
		t.Error("pure-Go fallback failed to install core file")
	}
}

// TestSweepExtracts confirms the crash-safe cleanup removes orphaned extraction
// dirs (whatever their contents) while leaving unrelated entries — including a
// name-matching plain file — untouched.
func TestSweepExtracts(t *testing.T) {
	dir := t.TempDir()

	orphan1 := filepath.Join(dir, tempExtractPrefix+"111")
	orphan2 := filepath.Join(dir, tempExtractPrefix+"222")
	for _, d := range []string{orphan1, orphan2} {
		if err := os.MkdirAll(filepath.Join(d, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "sub", "f.dds"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	keepDir := filepath.Join(dir, "unrelated")
	if err := os.MkdirAll(keepDir, 0o755); err != nil {
		t.Fatal(err)
	}
	keepFile := filepath.Join(dir, tempExtractPrefix+"stray.txt") // matches the glob but is a file
	if err := os.WriteFile(keepFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	n, err := sweepExtracts(dir)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("removed = %d, want 2", n)
	}
	if exists(orphan1) || exists(orphan2) {
		t.Error("orphaned extraction dirs should be removed")
	}
	if !exists(keepDir) {
		t.Error("unrelated dir must be preserved")
	}
	if !exists(keepFile) {
		t.Error("a name-matching plain file (not a dir) must be preserved")
	}
}

// TestReadArchiveFiles confirms the batch extractor returns exactly the
// requested entries with correct contents, extracts nothing else, and treats an
// empty request as a no-op (never a full-archive extract).
func TestReadArchiveFiles(t *testing.T) {
	archive := make7z(t, map[string]string{
		"Screens/a.jpg":  "aaa",
		"Screens/b.jpg":  "bbb",
		"core/thing.dds": "core",
	})

	got, err := ReadArchiveFiles(archive, []string{"Screens/a.jpg", "core/thing.dds"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || string(got["Screens/a.jpg"]) != "aaa" || string(got["core/thing.dds"]) != "core" {
		t.Fatalf("unexpected result: %v", got)
	}
	if _, ok := got["Screens/b.jpg"]; ok {
		t.Error("unrequested entry must not be returned")
	}

	empty, err := ReadArchiveFiles(archive, nil)
	if err != nil || len(empty) != 0 {
		t.Errorf("empty request = (%v, %v), want (map{}, nil)", empty, err)
	}
}

func TestSevenListExcludesDirs(t *testing.T) {
	archive := make7z(t, map[string]string{
		"a/b/c.txt": "x",
		"d.txt":     "y",
	})
	names, err := sevenList(archive)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, n := range names {
		got[n] = true
	}
	if !got["a/b/c.txt"] || !got["d.txt"] {
		t.Fatalf("missing expected files: %v", names)
	}
	for _, n := range names {
		if n == "a" || n == "a/b" {
			t.Errorf("directory %q should be excluded", n)
		}
	}
}
