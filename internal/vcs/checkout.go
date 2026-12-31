package vcs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Snapshot is the pack state a checkout restored, for the app to rebuild its profile
// and re-deploy from. Removed lists components that the previous HEAD tracked but the
// target doesn't — the caller may prune their folders (they're recoverable from the
// store, so it's data-safe), skipping any shared with other packs.
type Snapshot struct {
	Components []CommitComponent
	Plugins    []string
	Background string
	Removed    []CommitComponent
}

// CompChange is one component's difference between two commits.
type CompChange struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Change string `json:"change"` // added | removed | content | enabled | disabled | moved
}

// DiffResult summarizes the changes from commit a to commit b.
type DiffResult struct {
	Components        []CompChange `json:"components"`
	PluginsChanged    bool         `json:"pluginsChanged"`
	BackgroundChanged bool         `json:"backgroundChanged"`
}

// Diff reports what changed from commit aHash to bHash. Either hash may be "" to
// mean the empty state (e.g. diffing the very first commit against nothing).
func (r *Repo) Diff(aHash, bHash string) (DiffResult, error) {
	a, err := r.commitOrEmpty(aHash)
	if err != nil {
		return DiffResult{}, err
	}
	b, err := r.commitOrEmpty(bHash)
	if err != nil {
		return DiffResult{}, err
	}
	return diffCommits(a, b), nil
}

// Status reports the working tree (spec) against HEAD — the uncommitted changes,
// exactly like `git status`. It hashes the working files (read-only, via the stat
// cache) without touching the object store.
func (r *Repo) Status(spec SnapshotSpec) (DiffResult, error) {
	head, err := r.commitOrEmpty(r.Head())
	if err != nil {
		return DiffResult{}, err
	}

	work := Commit{
		Plugins:    spec.Plugins,
		Background: spec.Background,
	}
	for _, s := range spec.Components {
		hash, _, herr := r.componentTree(s, false)
		if herr != nil {
			return DiffResult{}, herr
		}
		work.Components = append(work.Components, CommitComponent{
			Kind: s.Kind, ID: s.ID, Enabled: s.Enabled, Priority: s.Priority, Content: hash,
		})
	}
	sortComponents(work.Components)

	if err := r.saveIndex(); err != nil { // persist any newly-computed file hashes
		return DiffResult{}, err
	}
	return diffCommits(head, work), nil
}

// diffCommits computes the changes from commit a to commit b.
func diffCommits(a, b Commit) DiffResult {
	index := func(c Commit) map[string]CommitComponent {
		m := map[string]CommitComponent{}
		for _, comp := range c.Components {
			m[comp.Kind+"/"+comp.ID] = comp
		}
		return m
	}
	am, bm := index(a), index(b)

	var d DiffResult
	for key, bc := range bm {
		ac, ok := am[key]
		switch {
		case !ok:
			d.Components = append(d.Components, CompChange{bc.Kind, bc.ID, "added"})
		case ac.Content != bc.Content:
			d.Components = append(d.Components, CompChange{bc.Kind, bc.ID, "content"})
		case ac.Enabled != bc.Enabled:
			ch := "enabled"
			if !bc.Enabled {
				ch = "disabled"
			}
			d.Components = append(d.Components, CompChange{bc.Kind, bc.ID, ch})
		case ac.Priority != bc.Priority:
			d.Components = append(d.Components, CompChange{bc.Kind, bc.ID, "moved"})
		}
	}
	for key, ac := range am {
		if _, ok := bm[key]; !ok {
			d.Components = append(d.Components, CompChange{ac.Kind, ac.ID, "removed"})
		}
	}

	d.PluginsChanged = !equalStrings(a.Plugins, b.Plugins)
	d.BackgroundChanged = a.Background != b.Background
	return d
}

func (r *Repo) commitOrEmpty(hash string) (Commit, error) {
	if hash == "" {
		return Commit{}, nil
	}
	return r.ReadCommit(hash)
}

// ── checkout (revert) ────────────────────────────────────────────────────────────

type checkoutJournal struct {
	Ref     string `json:"ref"`    // original branch name or commit hash requested
	Target  string `json:"target"` // resolved commit hash
	ModsDir string `json:"modsDir"`
}

func (r *Repo) journalPath() string { return filepath.Join(r.dir, "journal.json") }

// PendingCheckout returns the ref of an interrupted checkout, if any, so startup
// recovery can finish it (re-resolving the ref restores branch attachment, not just a
// detached hash). modsDir is the dir the checkout targeted.
func (r *Repo) PendingCheckout() (ref, modsDir string, ok bool) {
	var j checkoutJournal
	data, err := os.ReadFile(r.journalPath())
	if err != nil || json.Unmarshal(data, &j) != nil {
		return "", "", false
	}
	ref = j.Ref
	if ref == "" {
		ref = j.Target // legacy journal stored only the resolved hash
	}
	if ref == "" {
		return "", "", false
	}
	return ref, j.ModsDir, true
}

// pendingCheckoutRaw returns the (ref, resolvedTarget) of a pending checkout for GC
// rooting, so an in-flight detached target isn't swept.
func (r *Repo) pendingCheckoutRaw() (ref, target string, ok bool) {
	var j checkoutJournal
	data, err := os.ReadFile(r.journalPath())
	if err != nil || json.Unmarshal(data, &j) != nil {
		return "", "", false
	}
	return j.Ref, j.Target, j.Ref != "" || j.Target != ""
}

// Checkout makes the working tree (mods under modsDir, root mods under
// modsDir/.root) match the given ref — a branch name or a commit hash — then moves
// HEAD: attached to the branch when ref is a branch, detached when ref is a bare
// commit. The work is journaled first and is fully idempotent (content-addressed
// materialization), so an interrupted checkout can be replayed by ResumeCheckout. It
// returns the restored state for the caller to rebuild its profile and re-deploy.
//
// Components present in the current HEAD but absent from the target are NOT deleted
// from disk: mod folders are shared across packs, so checkout only restores file
// CONTENT for components in the target and leaves orphans inert (the rebuilt profile
// simply won't reference them).
func (r *Repo) Checkout(modsDir, ref string) (Snapshot, error) {
	// Resolve ref → target commit + whether we attach to a branch.
	target := ""
	attachBranch := ""
	if h := r.branchHash(ref); h != "" {
		target, attachBranch = h, ref
	} else if r.isCommit(ref) {
		target = ref // detached
	} else {
		return Snapshot{}, fmt.Errorf("unknown branch or commit %q", ref)
	}

	prevHead := r.Head()

	j, _ := json.Marshal(checkoutJournal{Ref: ref, Target: target, ModsDir: modsDir})
	if err := writeAtomic(r.journalPath(), j, 0o644); err != nil {
		return Snapshot{}, err
	}

	c, err := r.ReadCommit(target)
	if err != nil {
		return Snapshot{}, err
	}

	for _, comp := range c.Components {
		dir := r.componentDir(modsDir, comp.Kind, comp.ID)
		tree, terr := r.ReadContentTree(comp.Content)
		if terr != nil {
			return Snapshot{}, fmt.Errorf("read tree for %s/%s: %w", comp.Kind, comp.ID, terr)
		}
		if err := r.materializeTree(dir, tree); err != nil {
			return Snapshot{}, err
		}
	}

	// Components the previous HEAD tracked but the target doesn't — recoverable from
	// the store, so the caller can safely prune their folders (git removes tracked
	// files on checkout; untracked/uncommitted mods are left alone since they're not
	// in prevHead).
	var removed []CommitComponent
	if prevHead != "" && prevHead != target {
		if prev, perr := r.ReadCommit(prevHead); perr == nil {
			inTarget := map[string]bool{}
			for _, comp := range c.Components {
				inTarget[comp.Kind+"/"+comp.ID] = true
			}
			for _, comp := range prev.Components {
				if !inTarget[comp.Kind+"/"+comp.ID] {
					removed = append(removed, comp)
				}
			}
		}
	}

	if attachBranch != "" {
		if err := r.setHEADToBranch(attachBranch); err != nil {
			return Snapshot{}, err
		}
	} else if err := r.setHEADDetached(target); err != nil {
		return Snapshot{}, err
	}
	_ = r.saveIndex()
	_ = os.Remove(r.journalPath())

	return Snapshot{Components: c.Components, Plugins: c.Plugins, Background: c.Background, Removed: removed}, nil
}

// componentDir resolves where a component's files live on disk.
func (r *Repo) componentDir(modsDir, kind, id string) string {
	if kind == KindRoot {
		return filepath.Join(modsDir, ".root", id)
	}
	return filepath.Join(modsDir, id)
}

// materializeTree writes every file in the tree into dir (restoring exact content)
// and prunes any file in dir that the tree doesn't list, so the folder ends up an
// exact match for the snapshot.
func (r *Repo) materializeTree(dir string, tree ContentTree) error {
	want := make(map[string]FileRec, len(tree.Files))
	for _, f := range tree.Files {
		want[filepath.FromSlash(f.Path)] = f
		dst := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := r.materializeFile(dst, f); err != nil {
			return err
		}
	}

	// Prune files not in the snapshot.
	var stale []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(dir, p)
		if rerr != nil {
			return nil
		}
		if _, ok := want[rel]; !ok {
			stale = append(stale, p)
		}
		return nil
	})
	for _, p := range stale {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	pruneEmptyDirs(dir)
	return nil
}

// materializeFile writes one blob to dst, skipping the write when dst already holds
// the wanted content (verified via the stat cache).
func (r *Repo) materializeFile(dst string, f FileRec) error {
	if info, err := os.Stat(dst); err == nil {
		if rec, ok := r.index[dst]; ok && rec.Hash == f.Hash && rec.Size == info.Size() && rec.ModNano == info.ModTime().UnixNano() {
			return nil
		}
		// Fall through and rewrite if the cache can't vouch for the content.
	}

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	src, err := os.Open(r.objectPath(f.Hash))
	if err != nil {
		return fmt.Errorf("missing blob %s for %s: %w", f.Hash, filepath.Base(dst), err)
	}
	defer src.Close()

	tmp := dst + ".vcs-tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	h := sha256.New()
	_, cerr := io.Copy(io.MultiWriter(out, h), src)
	closeErr := out.Close()
	if cerr != nil {
		os.Remove(tmp)
		return cerr
	}
	if closeErr != nil {
		os.Remove(tmp)
		return closeErr
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != f.Hash {
		os.Remove(tmp)
		return fmt.Errorf("blob %s corrupt (got %s)", f.Hash, got)
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	if info, err := os.Stat(dst); err == nil {
		r.index[dst] = indexRec{Size: info.Size(), ModNano: info.ModTime().UnixNano(), Hash: f.Hash}
	}
	return nil
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// pruneEmptyDirs removes empty subdirectories under root (but keeps root itself).
func pruneEmptyDirs(root string) {
	var dirs []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && p != root {
			dirs = append(dirs, p)
		}
		return nil
	})
	// Remove deepest first.
	for i := len(dirs) - 1; i >= 0; i-- {
		if entries, err := os.ReadDir(dirs[i]); err == nil && len(entries) == 0 {
			_ = os.Remove(dirs[i])
		}
	}
}
