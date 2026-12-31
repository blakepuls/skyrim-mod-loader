package main

import (
	"os"
	"path/filepath"
	"testing"

	"skyrim-mod-loader/internal/store"
)

// TestStageSksePlugin verifies the SKSE-mode deploy step copies the hook DLL
// into <game>\Data\SKSE\Plugins so SKSE can load it as a plugin.
func TestStageSksePlugin(t *testing.T) {
	gameDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(gameDir, "Data"), 0o755); err != nil {
		t.Fatal(err)
	}

	a := NewApp()
	a.cfg = store.Config{GamePath: gameDir}

	dst, err := a.stageSksePlugin()
	if err != nil {
		// The hook DLL must be built (make vfs) for this to pass.
		t.Skipf("stageSksePlugin: %v (build the VFS first)", err)
	}

	want := filepath.Join(gameDir, "Data", "SKSE", "Plugins", "vfs-hook.dll")
	if dst != want {
		t.Fatalf("staged at %q, want %q", dst, want)
	}
	if !fileExists(want) {
		t.Fatalf("plugin not present at %q", want)
	}
	if a.stagedPlugin != want {
		t.Fatalf("stagedPlugin = %q, want %q", a.stagedPlugin, want)
	}
}

// TestInjectionMode confirms mode selection keys off a valid SKSE loader path.
func TestInjectionMode(t *testing.T) {
	a := NewApp()

	a.cfg = store.Config{}
	if got := a.injectionModeLocked(); got != "inject" {
		t.Fatalf("no SKSE configured: got %q, want inject", got)
	}

	loader := filepath.Join(t.TempDir(), "skse64_loader.exe")
	if err := os.WriteFile(loader, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.cfg = store.Config{SkseExe: loader}
	if got := a.injectionModeLocked(); got != "skse" {
		t.Fatalf("SKSE configured: got %q, want skse", got)
	}

	a.cfg = store.Config{SkseExe: filepath.Join(t.TempDir(), "missing.exe")}
	if got := a.injectionModeLocked(); got != "inject" {
		t.Fatalf("missing SKSE loader: got %q, want inject", got)
	}
}
