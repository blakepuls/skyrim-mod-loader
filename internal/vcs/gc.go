package vcs

import (
	"os"
	"path/filepath"
	"strings"
)

// GCResult reports what a garbage-collection pass removed.
type GCResult struct {
	Objects int `json:"objects"` // blobs + trees deleted
	Commits int `json:"commits"` // commit objects deleted
}

// GC prunes objects (blobs + content-trees) and commits that are no longer reachable
// from any branch tip, the current HEAD, or a pending checkout. Reachability is the
// transitive closure: roots → commit parents → each commit's component trees → each
// tree's blobs. It is safe to run anytime: the working tree's uncommitted files are
// never blobbed (Status hashes dry), so only committed content lives in the store,
// and a stale stat-cache entry self-heals (ensureBlob re-creates a missing blob).
func (r *Repo) GC() (GCResult, error) {
	reachObj := map[string]bool{}    // tree + blob hashes to keep
	reachCommit := map[string]bool{} // commit hashes to keep

	// Roots: every branch tip, the resolved HEAD, and any interrupted checkout target
	// (so a detached commit being checked out isn't swept mid-operation).
	var stack []string
	for _, b := range r.branchNames() {
		if h := r.branchHash(b); h != "" {
			stack = append(stack, h)
		}
	}
	if h := r.Head(); h != "" {
		stack = append(stack, h)
	}
	if _, target, ok := r.pendingCheckoutRaw(); ok && target != "" {
		stack = append(stack, target)
	}

	for len(stack) > 0 {
		h := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if h == "" || reachCommit[h] {
			continue
		}
		c, err := r.ReadCommit(h)
		if err != nil {
			continue // a missing ancestor just truncates the walk
		}
		reachCommit[h] = true
		for _, comp := range c.Components {
			if comp.Content == "" || reachObj[comp.Content] {
				continue
			}
			reachObj[comp.Content] = true
			if tree, terr := r.ReadContentTree(comp.Content); terr == nil {
				for _, f := range tree.Files {
					reachObj[f.Hash] = true
				}
			}
		}
		if c.Parent != "" {
			stack = append(stack, c.Parent)
		}
	}

	var res GCResult

	// Sweep objects: objects/<ab>/<rest…>. The hash is dir+name.
	objRoot := filepath.Join(r.dir, "objects")
	shards, _ := os.ReadDir(objRoot)
	for _, shard := range shards {
		if !shard.IsDir() || len(shard.Name()) != 2 {
			continue
		}
		files, _ := os.ReadDir(filepath.Join(objRoot, shard.Name()))
		for _, f := range files {
			if f.IsDir() || strings.HasSuffix(f.Name(), ".tmp") {
				continue
			}
			hash := shard.Name() + f.Name()
			if reachObj[hash] {
				continue
			}
			if os.Remove(filepath.Join(objRoot, shard.Name(), f.Name())) == nil {
				res.Objects++
			}
		}
		// Drop the shard dir if it's now empty.
		if entries, _ := os.ReadDir(filepath.Join(objRoot, shard.Name())); len(entries) == 0 {
			_ = os.Remove(filepath.Join(objRoot, shard.Name()))
		}
	}

	// Sweep commits: commits/<hash>.json.
	commitFiles, _ := os.ReadDir(filepath.Join(r.dir, "commits"))
	for _, f := range commitFiles {
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		hash := strings.TrimSuffix(f.Name(), ".json")
		if reachCommit[hash] {
			continue
		}
		if os.Remove(filepath.Join(r.dir, "commits", f.Name())) == nil {
			res.Commits++
		}
	}

	return res, nil
}
