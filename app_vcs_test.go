package main

import (
	"os"
	"path/filepath"
	"testing"

	"skyrim-mod-loader/internal/modmeta"
	"skyrim-mod-loader/internal/store"
)

// These exercise the full app→vcs wiring (commit / status / branch / checkout / gc /
// prune) the way the frontend drives it, without the React layer — the part that was
// previously only proven inside the vcs package.

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newTestApp wires an App against a temp APPDATA + mods dir, with the given mod
// folders already on disk, and scans them in.
func newTestApp(t *testing.T, mods map[string]string) (*App, string) {
	t.Helper()
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("SML_INSTANCE", t.TempDir())
	st, err := store.New()
	if err != nil {
		t.Fatal(err)
	}
	meta, err := modmeta.NewStore(st.Root())
	if err != nil {
		t.Fatal(err)
	}
	modsDir := t.TempDir()
	for rel, content := range mods {
		writeFile(t, filepath.Join(modsDir, filepath.FromSlash(rel)), content)
	}
	a := &App{store: st, meta: meta}
	a.cfg = st.LoadConfig()
	a.cfg.ModsDir = modsDir
	a.profile = store.Profile{ID: "default", Name: "Default"}
	a.rescan()
	return a, modsDir
}

func TestAppCommitStatusFlow(t *testing.T) {
	a, _ := newTestApp(t, map[string]string{
		"SMIM/a.nif":      "v1",
		"SkyUI/skyui.swf": "ui",
	})

	// Before any commit, both mods read as uncommitted additions.
	if n := a.GetPackStatusCount(); n < 2 {
		t.Fatalf("expected >=2 uncommitted changes pre-commit, got %d", n)
	}

	res, err := a.CommitPack("initial")
	if err != nil || !res.Committed {
		t.Fatalf("commit: committed=%v err=%v", res.Committed, err)
	}
	if n := a.GetPackStatusCount(); n != 0 {
		t.Fatalf("expected clean tree after commit, got %d changes", n)
	}

	// A re-commit with no changes is a no-op (committed=false, no error).
	if res, err := a.CommitPack("noop"); err != nil || res.Committed {
		t.Errorf("expected no-op commit, got committed=%v err=%v", res.Committed, err)
	}

	// Toggle a mod → exactly one pending change, then it commits.
	if err := a.SetModEnabled("SMIM", true); err != nil {
		t.Fatal(err)
	}
	if n := a.GetPackStatusCount(); n != 1 {
		t.Fatalf("expected 1 change after enabling SMIM, got %d", n)
	}
	if res, err := a.CommitPack("enable smim"); err != nil || !res.Committed {
		t.Fatalf("second commit: %v", err)
	}
	if got := len(a.GetPackHistory()); got != 2 {
		t.Fatalf("expected 2 commits, got %d", got)
	}
}

func TestAppBranchAndCheckout(t *testing.T) {
	a, _ := newTestApp(t, map[string]string{"SMIM/a.nif": "v1"})
	if _, err := a.CommitPack("base"); err != nil {
		t.Fatal(err)
	}

	st := a.GetPackVcsState()
	if st.Branch != "main" || st.Detached {
		t.Fatalf("expected on main, got %+v", st)
	}

	if err := a.CreateBranch("experiment"); err != nil {
		t.Fatal(err)
	}
	if a.GetPackVcsState().Branch != "experiment" {
		t.Fatal("CreateBranch did not switch")
	}

	// Change content on the branch and commit.
	writeFile(t, filepath.Join(a.cfg.ModsDir, "SMIM", "a.nif"), "v2-exp")
	a.rescan()
	if _, err := a.CommitPack("risky edit"); err != nil {
		t.Fatal(err)
	}

	// Back to main → content restored.
	if err := a.Checkout("main"); err != nil {
		t.Fatal(err)
	}
	if a.GetPackVcsState().Branch != "main" {
		t.Fatal("checkout main did not attach HEAD")
	}
	if got := readFile(t, filepath.Join(a.cfg.ModsDir, "SMIM", "a.nif")); got != "v1" {
		t.Fatalf("main content = %q, want v1", got)
	}
}

func TestAppCheckoutPrunesAndGCs(t *testing.T) {
	// Start with one mod, commit, then add a second and commit.
	a, modsDir := newTestApp(t, map[string]string{"SMIM/a.nif": "v1"})
	first, err := a.CommitPack("smim only")
	if err != nil || !first.Committed {
		t.Fatal(err)
	}

	writeFile(t, filepath.Join(modsDir, "SkyUI", "skyui.swf"), "ui")
	a.rescan()
	second, err := a.CommitPack("add skyui")
	if err != nil || !second.Committed {
		t.Fatalf("add skyui commit: committed=%v err=%v", second.Committed, err)
	}
	if _, err := os.Stat(filepath.Join(modsDir, "SkyUI")); err != nil {
		t.Fatal("SkyUI should exist on disk")
	}

	// Revert to the first commit → SkyUI is a tracked removal and no other pack uses
	// it, so its folder is pruned from disk (data still recoverable from the store).
	if err := a.Checkout(first.Hash); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(modsDir, "SkyUI")); !os.IsNotExist(err) {
		t.Error("SkyUI folder should have been pruned on revert")
	}

	// Re-checking out the later commit restores SkyUI from the object store.
	if err := a.Checkout(second.Hash); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(modsDir, "SkyUI", "skyui.swf")); got != "ui" {
		t.Fatalf("SkyUI not restored from store: %q", got)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
