package vcs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// MergeResult reports the outcome of a Merge.
type MergeResult struct {
	Target        string `json:"target"`        // target branch name
	Hash          string `json:"hash"`          // target's tip after the merge
	FastForward   bool   `json:"fastForward"`   // target moved straight to source (no merge commit)
	AlreadyMerged bool   `json:"alreadyMerged"` // target already contained source — no-op
}

// isAncestor reports whether anc is an ancestor of (or equal to) desc by walking
// desc's parent chain. The empty hash precedes everything.
func (r *Repo) isAncestor(anc, desc string) bool {
	if anc == "" {
		return true
	}
	seen := map[string]bool{}
	for h := desc; h != "" && !seen[h]; {
		if h == anc {
			return true
		}
		seen[h] = true
		c, err := r.ReadCommit(h)
		if err != nil {
			return false
		}
		h = c.Parent
	}
	return false
}

// Merge brings sourceRef's pack state into targetBranch using "source wins" semantics,
// the only kind that makes sense for a pack (file content and load order aren't
// text-mergeable):
//
//   - target already contains source  → no-op (AlreadyMerged).
//   - target is an ancestor of source → fast-forward: target tip jumps to source.
//   - diverged                        → append a commit recording source's exact
//     snapshot onto target, with target's old tip as its single parent.
//
// HEAD is NOT moved; the caller checks out targetBranch to switch to the result. Merging
// is metadata-only — the content trees source references already exist, so no blobs are
// written.
func (r *Repo) Merge(targetBranch, sourceRef, message string) (MergeResult, error) {
	if err := validBranchName(targetBranch); err != nil {
		return MergeResult{}, fmt.Errorf("merge target: %w", err)
	}
	source := r.Resolve(sourceRef)
	if source == "" {
		return MergeResult{}, fmt.Errorf("unknown branch or commit %q", sourceRef)
	}
	targetTip := r.branchHash(targetBranch)
	exists := targetTip != "" || r.CurrentBranch() == targetBranch
	if !exists {
		return MergeResult{}, fmt.Errorf("branch %q does not exist", targetBranch)
	}
	if source == targetTip {
		return MergeResult{Target: targetBranch, Hash: targetTip, AlreadyMerged: true}, nil
	}

	// Unborn target, or target wholly behind source → fast-forward.
	if targetTip == "" || r.isAncestor(targetTip, source) {
		if err := r.setBranch(targetBranch, source); err != nil {
			return MergeResult{}, err
		}
		return MergeResult{Target: targetBranch, Hash: source, FastForward: true}, nil
	}
	// Target already contains source → nothing to bring over.
	if r.isAncestor(source, targetTip) {
		return MergeResult{Target: targetBranch, Hash: targetTip, AlreadyMerged: true}, nil
	}

	// Diverged → append a "source wins" snapshot commit onto target.
	sc, err := r.ReadCommit(source)
	if err != nil {
		return MergeResult{}, err
	}
	if message == "" {
		message = fmt.Sprintf("Merge %s into %s", sourceRef, targetBranch)
	}
	c := Commit{
		Parent:     targetTip,
		Message:    message,
		Time:       time.Now(),
		Components: sc.Components,
		Plugins:    sc.Plugins,
		Background: sc.Background,
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return MergeResult{}, err
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	if err := writeAtomic(r.commitPath(hash), data, 0o644); err != nil {
		return MergeResult{}, err
	}
	if err := r.setBranch(targetBranch, hash); err != nil {
		return MergeResult{}, err
	}
	return MergeResult{Target: targetBranch, Hash: hash}, nil
}
