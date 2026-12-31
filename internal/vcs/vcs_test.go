package vcs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// countObjects returns how many content-addressed objects exist (blobs + trees).
func countObjects(t *testing.T, repoDir string) int {
	t.Helper()
	n := 0
	_ = filepath.WalkDir(filepath.Join(repoDir, "objects"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !strings.HasPrefix(filepath.Base(p), "blob-") {
			n++
		}
		return nil
	})
	return n
}

// specFor builds a snapshot spec for a single mod folder.
func specFor(modsDir, id, msg string, enabled bool) SnapshotSpec {
	return SnapshotSpec{
		Message:    msg,
		Components: []ComponentSpec{{Kind: KindMod, ID: id, Enabled: enabled, Priority: 0, Dir: filepath.Join(modsDir, id)}},
		Plugins:    []string{id + ".esp"},
	}
}

func TestCommitNoOpWhenUnchanged(t *testing.T) {
	modsDir := t.TempDir()
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "data")
	repo, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	if _, ok, err := repo.Commit(specFor(modsDir, "SMIM", "first", true)); err != nil || !ok {
		t.Fatalf("first commit: ok=%v err=%v", ok, err)
	}
	// Identical working tree → no new commit.
	if _, ok, err := repo.Commit(specFor(modsDir, "SMIM", "second", true)); err != nil || ok {
		t.Fatalf("expected no-op second commit: ok=%v err=%v", ok, err)
	}
	log, _ := repo.Log()
	if len(log) != 1 {
		t.Fatalf("expected 1 commit, got %d", len(log))
	}
}

func TestCommitDedupAndContentChange(t *testing.T) {
	modsDir := t.TempDir()
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "data")
	repo, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	if _, ok, err := repo.Commit(specFor(modsDir, "SMIM", "first", true)); err != nil || !ok {
		t.Fatal(err)
	}
	objsAfterFirst := countObjects(t, repo.Dir())

	// A state-only change (disable) must add NO new content objects — only a small
	// commit object (stored under commits/, not objects/).
	if _, ok, err := repo.Commit(specFor(modsDir, "SMIM", "disable", false)); err != nil || !ok {
		t.Fatalf("disable commit: ok=%v err=%v", ok, err)
	}
	if got := countObjects(t, repo.Dir()); got != objsAfterFirst {
		t.Errorf("state-only commit added objects: %d -> %d", objsAfterFirst, got)
	}

	// A content change must add a new blob + a new tree object.
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "data-v2")
	if _, ok, err := repo.Commit(specFor(modsDir, "SMIM", "edit", false)); err != nil || !ok {
		t.Fatalf("edit commit: ok=%v err=%v", ok, err)
	}
	if got := countObjects(t, repo.Dir()); got != objsAfterFirst+2 {
		t.Errorf("content commit objects: want %d, got %d", objsAfterFirst+2, got)
	}
}

func TestCheckoutRestoresContent(t *testing.T) {
	modsDir := t.TempDir()
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v1")
	write(t, filepath.Join(modsDir, "SMIM", "keep.txt"), "keep")
	repo, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	first, ok, err := repo.Commit(specFor(modsDir, "SMIM", "v1", true))
	if err != nil || !ok {
		t.Fatal(err)
	}

	// Mutate the working tree: change a file and add a new one.
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v2")
	write(t, filepath.Join(modsDir, "SMIM", "extra.nif"), "extra")
	if _, ok, err := repo.Commit(specFor(modsDir, "SMIM", "v2", true)); err != nil || !ok {
		t.Fatal(err)
	}

	// Revert to the first commit.
	snap, err := repo.Checkout(modsDir, first.Hash)
	if err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(modsDir, "SMIM", "a.nif")) != "v1" {
		t.Error("a.nif not reverted to v1")
	}
	if read(t, filepath.Join(modsDir, "SMIM", "keep.txt")) != "keep" {
		t.Error("keep.txt lost")
	}
	if _, err := os.Stat(filepath.Join(modsDir, "SMIM", "extra.nif")); !os.IsNotExist(err) {
		t.Error("extra.nif should have been pruned on revert")
	}
	if repo.Head() != first.Hash {
		t.Error("HEAD not moved to reverted commit")
	}
	if len(snap.Components) != 1 || snap.Components[0].ID != "SMIM" {
		t.Errorf("snapshot components wrong: %+v", snap.Components)
	}

	// Re-running the same checkout is a safe no-op (idempotent replay).
	if _, err := repo.Checkout(modsDir, first.Hash); err != nil {
		t.Fatalf("idempotent re-checkout failed: %v", err)
	}
	if read(t, filepath.Join(modsDir, "SMIM", "a.nif")) != "v1" {
		t.Error("re-checkout disturbed content")
	}
}

func TestFreshRepoStartsOnMain(t *testing.T) {
	repo, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Before any commit, the repo is on an unborn "main".
	if repo.CurrentBranch() != DefaultBranch {
		t.Fatalf("fresh repo branch = %q, want %q", repo.CurrentBranch(), DefaultBranch)
	}
	if repo.Head() != "" {
		t.Fatalf("fresh repo should have no commit, head = %q", repo.Head())
	}
	if repo.Detached() {
		t.Fatal("fresh repo should not be detached")
	}
	bs := repo.Branches()
	if len(bs) != 1 || bs[0].Name != DefaultBranch || !bs[0].Current {
		t.Fatalf("fresh repo branches = %+v", bs)
	}

	// The first commit lands on main without any extra setup.
	modsDir := t.TempDir()
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v1")
	if _, ok, err := repo.Commit(specFor(modsDir, "SMIM", "first", true)); err != nil || !ok {
		t.Fatalf("first commit: ok=%v err=%v", ok, err)
	}
	if repo.CurrentBranch() != DefaultBranch || repo.Head() == "" {
		t.Fatalf("after first commit branch=%q head=%q", repo.CurrentBranch(), repo.Head())
	}
}

func TestBranchesAndCheckout(t *testing.T) {
	modsDir := t.TempDir()
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v1")
	repo, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	// First commit creates the default branch.
	if _, ok, err := repo.Commit(specFor(modsDir, "SMIM", "v1", true)); err != nil || !ok {
		t.Fatal(err)
	}
	if repo.CurrentBranch() != DefaultBranch {
		t.Fatalf("first commit should be on %q, got %q", DefaultBranch, repo.CurrentBranch())
	}
	base := repo.Head()

	// Branch off and commit a change on the branch.
	if err := repo.CreateBranch("experiment"); err != nil {
		t.Fatal(err)
	}
	if repo.CurrentBranch() != "experiment" {
		t.Fatalf("expected to be on experiment, got %q", repo.CurrentBranch())
	}
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v2-experiment")
	if _, ok, err := repo.Commit(specFor(modsDir, "SMIM", "risky", true)); err != nil || !ok {
		t.Fatal(err)
	}

	// main is untouched; experiment advanced.
	branches := repo.Branches()
	if len(branches) != 2 {
		t.Fatalf("expected 2 branches, got %+v", branches)
	}

	// Switch back to main → working tree restored to v1.
	if _, err := repo.Checkout(modsDir, DefaultBranch); err != nil {
		t.Fatal(err)
	}
	if repo.CurrentBranch() != DefaultBranch || repo.Head() != base {
		t.Fatalf("checkout main: branch=%q head=%q", repo.CurrentBranch(), repo.Head())
	}
	if read(t, filepath.Join(modsDir, "SMIM", "a.nif")) != "v1" {
		t.Error("main checkout did not restore v1")
	}
}

func TestDetachedCommitRefused(t *testing.T) {
	modsDir := t.TempDir()
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v1")
	repo, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c1, _, _ := repo.Commit(specFor(modsDir, "SMIM", "v1", true))
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v2")
	repo.Commit(specFor(modsDir, "SMIM", "v2", true))

	// Detach onto the first commit.
	if _, err := repo.Checkout(modsDir, c1.Hash); err != nil {
		t.Fatal(err)
	}
	if !repo.Detached() {
		t.Fatal("expected detached HEAD after checking out a bare commit")
	}
	// Committing while detached must be refused (would orphan the checkpoint).
	if _, _, err := repo.Commit(specFor(modsDir, "SMIM", "oops", true)); err == nil {
		t.Error("expected detached commit to be refused")
	}
	// Creating a branch here makes commits possible again.
	if err := repo.CreateBranch("rescue"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v3")
	if _, ok, err := repo.Commit(specFor(modsDir, "SMIM", "saved", true)); err != nil || !ok {
		t.Fatalf("commit after branching should succeed: ok=%v err=%v", ok, err)
	}
}

func TestStatusReportsWorkingChanges(t *testing.T) {
	modsDir := t.TempDir()
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v1")
	repo, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo.Commit(specFor(modsDir, "SMIM", "v1", true))

	// Clean working tree → no changes.
	st, err := repo.Status(specFor(modsDir, "SMIM", "v1", true))
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Components) != 0 {
		t.Fatalf("expected clean status, got %+v", st.Components)
	}

	// Disable the mod (state change) → one "disabled" entry, no new objects written.
	objsBefore := countObjects(t, repo.Dir())
	st, err = repo.Status(specFor(modsDir, "SMIM", "v1", false))
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Components) != 1 || st.Components[0].Change != "disabled" {
		t.Fatalf("expected one disabled change, got %+v", st.Components)
	}
	if countObjects(t, repo.Dir()) != objsBefore {
		t.Error("Status must not write objects to the store")
	}

	// Edit a file → content change reported.
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v2")
	st, _ = repo.Status(specFor(modsDir, "SMIM", "v1", true))
	if len(st.Components) != 1 || st.Components[0].Change != "content" {
		t.Fatalf("expected content change, got %+v", st.Components)
	}
}

func TestGCReclaimsUnreachable(t *testing.T) {
	modsDir := t.TempDir()
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v1")
	repo, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo.Commit(specFor(modsDir, "SMIM", "v1", true)) // on main

	// Branch off and commit unique content, then delete the branch → its commit +
	// objects become unreachable.
	if err := repo.CreateBranch("dead"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v2-unique")
	repo.Commit(specFor(modsDir, "SMIM", "v2", true))

	if _, err := repo.Checkout(modsDir, DefaultBranch); err != nil {
		t.Fatal(err)
	}
	objsWithDead := countObjects(t, repo.Dir())
	if err := repo.DeleteBranch("dead"); err != nil {
		t.Fatal(err)
	}

	res, err := repo.GC()
	if err != nil {
		t.Fatal(err)
	}
	if res.Objects == 0 || res.Commits == 0 {
		t.Fatalf("GC reclaimed nothing: %+v", res)
	}
	if countObjects(t, repo.Dir()) >= objsWithDead {
		t.Error("GC did not shrink the object store")
	}

	// main is intact and still checks out.
	if _, err := repo.Checkout(modsDir, DefaultBranch); err != nil {
		t.Fatalf("main broken after GC: %v", err)
	}
	if read(t, filepath.Join(modsDir, "SMIM", "a.nif")) != "v1" {
		t.Error("main content lost after GC")
	}
}

func TestGCKeepsReachable(t *testing.T) {
	modsDir := t.TempDir()
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v1")
	repo, _ := Open(t.TempDir())
	repo.Commit(specFor(modsDir, "SMIM", "v1", true))
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v2")
	repo.Commit(specFor(modsDir, "SMIM", "v2", true))

	before := countObjects(t, repo.Dir())
	res, err := repo.GC()
	if err != nil {
		t.Fatal(err)
	}
	// Both commits are reachable from main (tip → parent), so nothing is collected.
	if res.Objects != 0 || res.Commits != 0 {
		t.Fatalf("GC removed reachable data: %+v", res)
	}
	if countObjects(t, repo.Dir()) != before {
		t.Error("object count changed despite nothing collectable")
	}
}

func TestCheckoutReportsRemovedComponents(t *testing.T) {
	modsDir := t.TempDir()
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v1")
	repo, _ := Open(t.TempDir())
	first, _, _ := repo.Commit(SnapshotSpec{
		Message: "smim only",
		Components: []ComponentSpec{
			{Kind: KindMod, ID: "SMIM", Enabled: true, Dir: filepath.Join(modsDir, "SMIM")},
		},
	})

	// Add a second mod and commit.
	write(t, filepath.Join(modsDir, "SkyUI", "skyui.swf"), "ui")
	repo.Commit(SnapshotSpec{
		Message: "add skyui",
		Components: []ComponentSpec{
			{Kind: KindMod, ID: "SMIM", Enabled: true, Dir: filepath.Join(modsDir, "SMIM")},
			{Kind: KindMod, ID: "SkyUI", Enabled: true, Dir: filepath.Join(modsDir, "SkyUI")},
		},
	})

	// Revert to the first commit → SkyUI is a tracked removal.
	snap, err := repo.Checkout(modsDir, first.Hash)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Removed) != 1 || snap.Removed[0].ID != "SkyUI" {
		t.Fatalf("expected SkyUI reported as removed, got %+v", snap.Removed)
	}
}

func TestDiff(t *testing.T) {
	modsDir := t.TempDir()
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v1")
	repo, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c1, _, _ := repo.Commit(specFor(modsDir, "SMIM", "v1", true))
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v2")
	c2, _, _ := repo.Commit(specFor(modsDir, "SMIM", "v2", true))

	d, err := repo.Diff(c1.Hash, c2.Hash)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Components) != 1 || d.Components[0].Change != "content" {
		t.Errorf("expected one content change, got %+v", d.Components)
	}
}
