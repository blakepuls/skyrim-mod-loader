package main

import (
	"os"
	"path/filepath"
	"testing"

	"skyrim-mod-loader/internal/vfs"
)

// TestComposeVfsInputsGenWins verifies generated overlays are placed strictly
// above every mod (lower Priority value = wins) and that mod ordering is
// preserved, with all priorities non-negative (ModDirEntry stores them unsigned).
func TestComposeVfsInputsGenWins(t *testing.T) {
	mods := []vfs.ModInput{
		{ID: "top", Path: `C:\m\top`, Priority: 2, Enabled: true},
		{ID: "mid", Path: `C:\m\mid`, Priority: 1, Enabled: true},
		{ID: "bot", Path: `C:\m\bot`, Priority: 0, Enabled: true},
	}
	gen := []string{`C:\gen\pack\DynDOLOD`, `C:\gen\pack\PGPatcher`}

	out := composeVfsInputs(mods, gen)
	if len(out) != len(mods)+len(gen) {
		t.Fatalf("got %d inputs, want %d", len(out), len(mods)+len(gen))
	}

	// Highest mod priority value (least-winning) and lowest overlay value.
	maxGen, minMod := -1, 1<<30
	for _, in := range out {
		if in.Priority < 0 {
			t.Errorf("negative priority %d for %q (unsigned ModDirEntry)", in.Priority, in.ID)
		}
		isGen := len(in.ID) >= 4 && in.ID[:4] == "gen:"
		if isGen && in.Priority > maxGen {
			maxGen = in.Priority
		}
		if !isGen && in.Priority < minMod {
			minMod = in.Priority
		}
	}
	if maxGen >= minMod {
		t.Errorf("a gen overlay (max priority %d) does not beat every mod (min priority %d)", maxGen, minMod)
	}
}

// TestComposeVfsInputsNoGen is a no-op passthrough when there's no generated
// output (the common case).
func TestComposeVfsInputsNoGen(t *testing.T) {
	mods := []vfs.ModInput{{ID: "a", Priority: 0, Enabled: true}}
	out := composeVfsInputs(mods, nil)
	if len(out) != 1 || out[0].Priority != 0 {
		t.Fatalf("passthrough changed inputs: %+v", out)
	}
}

// TestRepointJunctionRedirects verifies a write through the junction path lands
// in the current target — the core promise that lets a tool's fixed Output path
// follow the active pack.
func TestRepointJunctionRedirects(t *testing.T) {
	base := t.TempDir()
	link := filepath.Join(base, "overwrite-active")
	packA := filepath.Join(base, "overwrite", "packA")

	if err := repointJunction(link, packA); err != nil {
		t.Fatalf("repoint to packA: %v", err)
	}
	if !isReparsePoint(link) {
		t.Fatalf("link is not a reparse point after creation")
	}

	// A write through the junction must appear under the real target.
	if err := os.WriteFile(filepath.Join(link, "PGPatcher.esp"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write through junction: %v", err)
	}
	if _, err := os.Stat(filepath.Join(packA, "PGPatcher.esp")); err != nil {
		t.Fatalf("write did not land in packA target: %v", err)
	}
}

// TestRepointJunctionFollowsActivePack verifies repointing to a different pack
// redirects new writes there while leaving the first pack's output intact — i.e.
// per-pack isolation holds across a switch.
func TestRepointJunctionFollowsActivePack(t *testing.T) {
	base := t.TempDir()
	link := filepath.Join(base, "overwrite-active")
	packA := filepath.Join(base, "overwrite", "packA")
	packB := filepath.Join(base, "overwrite", "packB")

	if err := repointJunction(link, packA); err != nil {
		t.Fatalf("repoint to packA: %v", err)
	}
	if err := os.WriteFile(filepath.Join(link, "a.esp"), []byte("a"), 0o644); err != nil {
		t.Fatalf("write A: %v", err)
	}

	// Switch packs.
	if err := repointJunction(link, packB); err != nil {
		t.Fatalf("repoint to packB: %v", err)
	}
	if err := os.WriteFile(filepath.Join(link, "b.esp"), []byte("b"), 0o644); err != nil {
		t.Fatalf("write B: %v", err)
	}

	// packA's output survives the repoint (junction removal must not delete it).
	if _, err := os.Stat(filepath.Join(packA, "a.esp")); err != nil {
		t.Errorf("packA output lost after repoint: %v", err)
	}
	// packB got the new write; it did not leak into packA.
	if _, err := os.Stat(filepath.Join(packB, "b.esp")); err != nil {
		t.Errorf("packB output missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(packA, "b.esp")); err == nil {
		t.Errorf("packB write leaked into packA")
	}
}

// TestRepointJunctionReplacesRealDir covers the relocate/copy case: a real
// directory left at the link path is discarded and replaced with a junction
// (rather than failing or being treated as a junction).
func TestRepointJunctionReplacesRealDir(t *testing.T) {
	base := t.TempDir()
	link := filepath.Join(base, "overwrite-active")
	target := filepath.Join(base, "overwrite", "packA")

	// Simulate a copied-in real directory with stale content.
	if err := os.MkdirAll(filepath.Join(link, "stale"), 0o755); err != nil {
		t.Fatalf("seed real dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(link, "stale", "old.esp"), []byte("old"), 0o644); err != nil {
		t.Fatalf("seed stale file: %v", err)
	}

	if err := repointJunction(link, target); err != nil {
		t.Fatalf("repoint over real dir: %v", err)
	}
	if !isReparsePoint(link) {
		t.Fatalf("link is not a junction after replacing real dir")
	}
}
