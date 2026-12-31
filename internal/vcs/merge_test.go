package vcs

import (
	"path/filepath"
	"testing"
)

// TestMergeFastForward: when main hasn't moved since the branch forked, merging the
// branch back fast-forwards main to the branch tip (no merge commit).
func TestMergeFastForward(t *testing.T) {
	modsDir := t.TempDir()
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v1")
	repo, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo.Commit(specFor(modsDir, "SMIM", "v1", true)) // on main
	if err := repo.CreateBranch("experiment"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v2")
	tip, _, _ := repo.Commit(specFor(modsDir, "SMIM", "v2", true)) // on experiment

	res, err := repo.Merge(DefaultBranch, "experiment", "")
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if !res.FastForward {
		t.Fatalf("expected fast-forward, got %+v", res)
	}
	if got := repo.branchHash(DefaultBranch); got != tip.Hash {
		t.Fatalf("main = %s, want %s", got, tip.Hash)
	}
}

// TestMergeDivergedSourceWins: when both branches advanced, merging appends a commit to
// the target whose state equals the source tip (source wins) with the target's old tip
// as parent.
func TestMergeDivergedSourceWins(t *testing.T) {
	modsDir := t.TempDir()
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v1")
	repo, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo.Commit(specFor(modsDir, "SMIM", "v1", true))
	if err := repo.CreateBranch("experiment"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "exp")
	expTip, _, _ := repo.Commit(specFor(modsDir, "SMIM", "exp", true)) // experiment advances

	// main advances independently.
	if _, err := repo.Checkout(modsDir, DefaultBranch); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "main2")
	mainTip, _, _ := repo.Commit(specFor(modsDir, "SMIM", "main2", true))

	res, err := repo.Merge(DefaultBranch, "experiment", "")
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if res.FastForward || res.AlreadyMerged {
		t.Fatalf("expected a divergent merge commit, got %+v", res)
	}
	mc, err := repo.ReadCommit(res.Hash)
	if err != nil {
		t.Fatal(err)
	}
	if mc.Parent != mainTip.Hash {
		t.Fatalf("merge parent = %s, want main tip %s", mc.Parent, mainTip.Hash)
	}
	// State must match the source (experiment) tip's content.
	exp, _ := repo.ReadCommit(expTip.Hash)
	if !sameState(mc, exp) {
		t.Fatalf("merge commit state does not match source tip")
	}
}

// TestRestoreCommitAppendsAndStaysAttached: restoring an old commit creates a NEW commit
// on the current branch (forward history preserved) and never detaches HEAD.
func TestRestoreCommitAppendsAndStaysAttached(t *testing.T) {
	modsDir := t.TempDir()
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v1")
	repo, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first, _, _ := repo.Commit(specFor(modsDir, "SMIM", "v1", true))
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v2")
	repo.Commit(specFor(modsDir, "SMIM", "v2", true))

	logBefore, _ := repo.Log()
	branch, ok, err := repo.RestoreCommit(first.Hash, "")
	if err != nil || !ok {
		t.Fatalf("restore: ok=%v err=%v", ok, err)
	}
	if branch != DefaultBranch {
		t.Fatalf("restore branch = %q, want %q", branch, DefaultBranch)
	}
	if repo.Detached() {
		t.Fatal("HEAD detached after restore — should stay on the branch")
	}
	logAfter, _ := repo.Log()
	if len(logAfter) != len(logBefore)+1 {
		t.Fatalf("expected one new commit, before=%d after=%d", len(logBefore), len(logAfter))
	}
	// New tip recreates the first commit's state.
	tip, _ := repo.ReadCommit(repo.Head())
	orig, _ := repo.ReadCommit(first.Hash)
	if !sameState(tip, orig) {
		t.Fatal("restored tip state does not match the target commit")
	}
}

// TestRestoreCommitNoOpWhenCurrent: restoring the commit you're already on does nothing.
func TestRestoreCommitNoOpWhenCurrent(t *testing.T) {
	modsDir := t.TempDir()
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v1")
	repo, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	head, _, _ := repo.Commit(specFor(modsDir, "SMIM", "v1", true))
	if _, ok, err := repo.RestoreCommit(head.Hash, ""); err != nil || ok {
		t.Fatalf("expected no-op restore: ok=%v err=%v", ok, err)
	}
}

// TestCreateBranchAtPastCommit: branching at an old commit points the new branch there
// and attaches HEAD to it (no detached state).
func TestCreateBranchAtPastCommit(t *testing.T) {
	modsDir := t.TempDir()
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v1")
	repo, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first, _, _ := repo.Commit(specFor(modsDir, "SMIM", "v1", true))
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v2")
	repo.Commit(specFor(modsDir, "SMIM", "v2", true))

	if err := repo.CreateBranchAt("rollback", first.Hash); err != nil {
		t.Fatalf("CreateBranchAt: %v", err)
	}
	if repo.CurrentBranch() != "rollback" {
		t.Fatalf("current branch = %q, want rollback", repo.CurrentBranch())
	}
	if repo.Detached() {
		t.Fatal("HEAD detached after CreateBranchAt")
	}
	if repo.Head() != first.Hash {
		t.Fatalf("rollback tip = %s, want %s", repo.Head(), first.Hash)
	}
}

// TestMergeAlreadyMerged: merging a branch that's already contained in the target is a
// no-op that reports AlreadyMerged.
func TestMergeAlreadyMerged(t *testing.T) {
	modsDir := t.TempDir()
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v1")
	repo, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo.Commit(specFor(modsDir, "SMIM", "v1", true))
	if err := repo.CreateBranch("experiment"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(modsDir, "SMIM", "a.nif"), "v2")
	repo.Commit(specFor(modsDir, "SMIM", "v2", true))
	// Fast-forward main up to experiment.
	if _, err := repo.Merge(DefaultBranch, "experiment", ""); err != nil {
		t.Fatal(err)
	}
	// experiment is now an ancestor of main → merging again is a no-op.
	res, err := repo.Merge(DefaultBranch, "experiment", "")
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if !res.AlreadyMerged {
		t.Fatalf("expected AlreadyMerged, got %+v", res)
	}
}
