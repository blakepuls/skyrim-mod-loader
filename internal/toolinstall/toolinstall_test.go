package toolinstall

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestCommonPrefix(t *testing.T) {
	cases := []struct {
		names []string
		want  string
	}{
		{[]string{"LOOT/LOOT.exe", "LOOT/resources/x.dll"}, "LOOT/"},
		{[]string{"LOOT.exe", "resources/x.dll"}, ""},     // file at root → no wrapper
		{[]string{"a/x", "b/y"}, ""},                       // two roots
		{[]string{"wrap/a/x", "wrap/b/y"}, "wrap/"},
	}
	for _, c := range cases {
		if got := commonPrefix(c.names); got != c.want {
			t.Errorf("commonPrefix(%v) = %q, want %q", c.names, got, c.want)
		}
	}
}

func TestExtractZipStripsWrapperAndFindExe(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "tool.zip")
	writeZip(t, archive, map[string]string{
		"SSEEdit 4.1.5/SSEEdit.exe":          "MZ",
		"SSEEdit 4.1.5/Edit Scripts/foo.pas": "// script",
	})

	dest := filepath.Join(dir, "out")
	if err := ExtractArchive(archive, dest); err != nil {
		t.Fatal(err)
	}
	// Wrapper folder stripped → exe lands directly under dest.
	if _, err := os.Stat(filepath.Join(dest, "SSEEdit.exe")); err != nil {
		t.Fatalf("expected SSEEdit.exe at dest root: %v", err)
	}

	exe, err := FindExe(dest, []string{"SSEEdit.exe", "xEdit.exe"})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(exe) != "SSEEdit.exe" {
		t.Errorf("FindExe = %q, want SSEEdit.exe", exe)
	}
}

func TestFindExeRespectsNamePriority(t *testing.T) {
	dir := t.TempDir()
	writeFileAt(t, filepath.Join(dir, "sub", "xEdit.exe"))
	writeFileAt(t, filepath.Join(dir, "SSEEdit.exe"))
	exe, err := FindExe(dir, []string{"SSEEdit.exe", "xEdit.exe"})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(exe) != "SSEEdit.exe" {
		t.Errorf("FindExe = %q, want the higher-priority SSEEdit.exe", exe)
	}
}

func TestCatalogWellFormed(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range Tools {
		if c.Kind == "" || c.Name == "" || len(c.ExeNames) == 0 {
			t.Errorf("%q: kind, name and at least one exe name are required", c.Name)
		}
		if seen[c.Kind] {
			t.Errorf("duplicate catalog kind %q", c.Kind)
		}
		seen[c.Kind] = true
		switch c.Source {
		case SourceGitHub:
			if c.Repo == "" {
				t.Errorf("%q: GitHub source needs a Repo", c.Name)
			}
		case SourceNexus:
			if c.Domain == "" || c.ModID == 0 {
				t.Errorf("%q: Nexus source needs Domain and ModID", c.Name)
			}
			if c.PageURL == "" {
				t.Errorf("%q: Nexus source needs a PageURL for the manual fallback", c.Name)
			}
		default:
			t.Errorf("%q: unknown source %q", c.Name, c.Source)
		}
	}
	// The tool this change adds must be installable.
	if _, ok := ByKind("pandora"); !ok {
		t.Error("pandora missing from the install catalog")
	}
}

func TestArchiveExtStripsQuery(t *testing.T) {
	if got := archiveExt("https://cdn.nexus/FNIS.7z?md5=abc&expires=1"); got != ".7z" {
		t.Errorf("archiveExt with query = %q, want .7z", got)
	}
	if got := archiveExt("BodySlide.zip"); got != ".zip" {
		t.Errorf("archiveExt = %q, want .zip", got)
	}
	if got := archiveExt("weird-no-ext"); got != ".7z" {
		t.Errorf("archiveExt default = %q, want .7z", got)
	}
}

func writeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := zip.NewWriter(f)
	for name, content := range files {
		fw, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeFileAt(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
}
