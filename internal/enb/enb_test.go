package enb

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallExtractsOnlyWrapperLibraries(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "enb.zip")
	makeZip(t, archive, map[string]string{
		"WrapperVersion/d3d11.dll":           "wrapper d3d11",
		"WrapperVersion/d3dcompiler_46e.dll": "wrapper compiler",
		"InjectorVersion/d3d11.dll":          "injector d3d11",
		"InjectorVersion/enbinjector.ini":    "injector config",
		"README.txt":                         "readme",
		"enbseries.ini":                      "preset config",
	})

	dst := t.TempDir()
	if err := Install(archive, dst); err != nil {
		t.Fatalf("Install: %v", err)
	}

	for _, name := range LibraryFiles {
		if _, err := os.Stat(filepath.Join(dst, name)); err != nil {
			t.Fatalf("expected %s: %v", name, err)
		}
	}
	if got := readFile(t, filepath.Join(dst, "d3d11.dll")); got != "wrapper d3d11" {
		t.Fatalf("d3d11.dll = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dst, "enbseries.ini")); !os.IsNotExist(err) {
		t.Fatalf("preset/config file should not be installed, err=%v", err)
	}
	if !IsInstalled(dst) {
		t.Fatal("IsInstalled returned false after install")
	}
}

func TestLatestCode(t *testing.T) {
	page := `
		<a href="mod_tesskyrimse_v0499.htm">v0.499</a>
		<a href="mod_tesskyrimse_v0503.htm">v0.503</a>
		<a href="enbseries_skyrimse_v0501.zip">download</a>
	`
	if got := latestCode(page); got != "0503" {
		t.Fatalf("latestCode = %q, want 0503", got)
	}
}

func makeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(out)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
