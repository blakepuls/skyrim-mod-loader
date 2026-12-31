package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"skyrim-mod-loader/internal/modmeta"
	"skyrim-mod-loader/internal/store"
	"skyrim-mod-loader/internal/vcs"
)

// PackCommitResult reports the outcome of a CommitPack call to the frontend.
type PackCommitResult struct {
	Committed bool   `json:"committed"` // false when the pack was unchanged (nothing to commit)
	Hash      string `json:"hash,omitempty"`
	Message   string `json:"message,omitempty"`
}

// openPackRepoLocked opens the version repo for the active pack, creating it on first
// use. Caller must hold a.mu.
func (a *App) openPackRepoLocked() (*vcs.Repo, error) {
	if a.store == nil {
		return nil, fmt.Errorf("storage unavailable")
	}
	dir := filepath.Join(a.store.Root(), "packs", a.profile.ID)
	return vcs.Open(dir)
}

// buildSnapshotSpecLocked captures the active profile's current on-disk state for a
// commit: every mod/root-mod that exists on disk (in priority order), its enabled
// state and provenance, plus the plugin order and background. Caller must hold a.mu.
func (a *App) buildSnapshotSpecLocked(message string) vcs.SnapshotSpec {
	spec := vcs.SnapshotSpec{
		Message:    message,
		Plugins:    append([]string(nil), a.profile.Plugins...),
		Background: a.profile.Background,
	}
	for i, ms := range a.profile.Mods {
		sm, ok := a.scanned[ms.ID]
		if !ok {
			continue
		}
		var meta json.RawMessage
		if a.meta != nil {
			if mm, ok := a.meta.Load(ms.ID); ok {
				meta, _ = json.Marshal(mm)
			}
		}
		spec.Components = append(spec.Components, vcs.ComponentSpec{
			Kind: vcs.KindMod, ID: ms.ID, Enabled: ms.Enabled, Priority: i, Meta: meta, Dir: sm.Path,
		})
	}
	for i, ms := range a.profile.RootMods {
		it, ok := a.rootScanned[ms.ID]
		if !ok {
			continue
		}
		spec.Components = append(spec.Components, vcs.ComponentSpec{
			Kind: vcs.KindRoot, ID: ms.ID, Enabled: ms.Enabled, Priority: i, Dir: it.Path,
		})
	}
	return spec
}

// CommitPack snapshots the active pack's current state into its version history. It
// returns Committed=false when nothing changed since the last commit.
func (a *App) CommitPack(message string) (PackCommitResult, error) {
	a.mu.Lock()
	repo, err := a.openPackRepoLocked()
	if err != nil {
		a.mu.Unlock()
		return PackCommitResult{}, err
	}
	spec := a.buildSnapshotSpecLocked(strings.TrimSpace(message))
	a.mu.Unlock()

	if len(spec.Components) == 0 {
		return PackCommitResult{}, fmt.Errorf("this pack has no installed mods to commit")
	}

	// Hashing happens outside the lock so a large pack doesn't freeze the UI's
	// other backend calls.
	info, ok, err := repo.Commit(spec)
	if err != nil {
		return PackCommitResult{}, err
	}
	if !ok {
		return PackCommitResult{Committed: false}, nil
	}
	return PackCommitResult{Committed: true, Hash: info.Hash, Message: info.Message}, nil
}

// GetPackHistory returns the active pack's commits, newest first. The frontend marks
// the current commit by matching against GetPackHead.
func (a *App) GetPackHistory() []vcs.CommitInfo {
	a.mu.Lock()
	repo, err := a.openPackRepoLocked()
	a.mu.Unlock()
	if err != nil {
		return nil
	}
	log, _ := repo.Log()
	return log
}

// GetPackHead returns the hash of the commit the active pack currently sits on.
func (a *App) GetPackHead() string {
	a.mu.Lock()
	repo, err := a.openPackRepoLocked()
	a.mu.Unlock()
	if err != nil {
		return ""
	}
	return repo.Head()
}

// PackVcsState is the active pack's version-control summary for the UI.
type PackVcsState struct {
	Head     string           `json:"head"`
	Branch   string           `json:"branch"`   // "" when detached
	Detached bool             `json:"detached"` // HEAD points at a bare commit
	Branches []vcs.BranchInfo `json:"branches"`
}

// GetPackVcsState returns the current branch/head plus the branch list.
func (a *App) GetPackVcsState() PackVcsState {
	a.mu.Lock()
	repo, err := a.openPackRepoLocked()
	a.mu.Unlock()
	if err != nil {
		return PackVcsState{}
	}
	return PackVcsState{
		Head:     repo.Head(),
		Branch:   repo.CurrentBranch(),
		Detached: repo.Detached(),
		Branches: repo.Branches(),
	}
}

// GetPackStatus returns the working tree's uncommitted changes vs. HEAD (git status).
func (a *App) GetPackStatus() (vcs.DiffResult, error) {
	a.mu.Lock()
	repo, err := a.openPackRepoLocked()
	spec := a.buildSnapshotSpecLocked("")
	a.mu.Unlock()
	if err != nil {
		return vcs.DiffResult{}, err
	}
	return repo.Status(spec)
}

// GetPackStatusCount returns how many uncommitted changes the active pack has, for
// the History tab's badge. 0 on any error (the badge just hides).
func (a *App) GetPackStatusCount() int {
	st, err := a.GetPackStatus()
	if err != nil {
		return 0
	}
	n := len(st.Components)
	if st.PluginsChanged {
		n++
	}
	if st.BackgroundChanged {
		n++
	}
	return n
}

// CreateBranch makes a new branch at the current commit and switches to it. The
// working tree is unchanged.
func (a *App) CreateBranch(name string) error {
	a.mu.Lock()
	repo, err := a.openPackRepoLocked()
	a.mu.Unlock()
	if err != nil {
		return err
	}
	return repo.CreateBranch(strings.TrimSpace(name))
}

// DeleteBranch removes a branch (not the current or the last one).
func (a *App) DeleteBranch(name string) error {
	a.mu.Lock()
	repo, err := a.openPackRepoLocked()
	a.mu.Unlock()
	if err != nil {
		return err
	}
	if derr := repo.DeleteBranch(name); derr != nil {
		return derr
	}
	// Deleting a branch is the main way commits become unreachable — collect them.
	if _, gerr := repo.GC(); gerr != nil {
		fmt.Fprintf(os.Stderr, "warning: gc after branch delete failed: %v\n", gerr)
	}
	return nil
}

// MergeBranch brings sourceRef's pack state into targetBranch ("source wins":
// fast-forward when possible, otherwise a snapshot commit — see vcs.Repo.Merge), then
// checks out targetBranch so the working tree, profile, and deployed pack reflect the
// merged result. Because the merged tip has the same content as sourceRef, the checkout
// materializes nothing new.
func (a *App) MergeBranch(targetBranch, sourceRef string) (vcs.MergeResult, error) {
	a.mu.Lock()
	repo, err := a.openPackRepoLocked()
	a.mu.Unlock()
	if err != nil {
		return vcs.MergeResult{}, err
	}
	res, err := repo.Merge(strings.TrimSpace(targetBranch), strings.TrimSpace(sourceRef), "")
	if err != nil {
		return vcs.MergeResult{}, err
	}
	if cerr := a.Checkout(targetBranch); cerr != nil {
		return res, cerr
	}
	return res, nil
}

// GcPack runs garbage collection on the active pack's repo and returns how many
// objects + commits were reclaimed.
func (a *App) GcPack() (vcs.GCResult, error) {
	a.mu.Lock()
	repo, err := a.openPackRepoLocked()
	a.mu.Unlock()
	if err != nil {
		return vcs.GCResult{}, err
	}
	return repo.GC()
}

// DiffCommit returns what a commit changed relative to its parent.
func (a *App) DiffCommit(hash string) (vcs.DiffResult, error) {
	a.mu.Lock()
	repo, err := a.openPackRepoLocked()
	a.mu.Unlock()
	if err != nil {
		return vcs.DiffResult{}, err
	}
	c, err := repo.ReadCommit(hash)
	if err != nil {
		return vcs.DiffResult{}, err
	}
	return repo.Diff(c.Parent, hash)
}

// Checkout restores the active pack's working tree (and profile) to a ref — a branch
// name or a commit hash — then re-deploys so it takes effect immediately. Checking
// out a branch attaches HEAD to it; checking out a bare commit detaches (the UI
// prompts to create a branch before committing).
func (a *App) Checkout(ref string) error {
	a.mu.Lock()
	repo, err := a.openPackRepoLocked()
	modsDir := a.cfg.ModsDir
	a.mu.Unlock()
	if err != nil {
		return err
	}

	snap, err := repo.Checkout(modsDir, ref)
	if err != nil {
		return err
	}
	a.applySnapshot(snap)
	a.pruneRemovedComponents(snap.Removed, modsDir)
	a.rescan()

	// Make the deployed state match the checked-out pack.
	if err := a.reconcileRoot(); err != nil {
		fmt.Fprintf(os.Stderr, "warning: root reconcile after checkout failed: %v\n", err)
	}
	a.republishIfActive()
	return nil
}

// pruneRemovedComponents deletes the folders of mods/root-mods that a checkout
// removed from the tracked set, so reverting to an older state leaves no cruft. It is
// data-safe (the content is still in the object store, restorable by checking out
// forward) and shared-safe: a mod referenced by another pack is left in place.
func (a *App) pruneRemovedComponents(removed []vcs.CommitComponent, modsDir string) {
	if len(removed) == 0 {
		return
	}
	a.mu.Lock()
	activeID := a.profile.ID
	var profiles []store.Profile
	if a.store != nil {
		profiles = a.store.ListProfiles()
	}
	a.mu.Unlock()

	usedMods, usedRoot := map[string]bool{}, map[string]bool{}
	for _, p := range profiles {
		if p.ID == activeID {
			continue
		}
		for _, m := range p.Mods {
			usedMods[m.ID] = true
		}
		for _, m := range p.RootMods {
			usedRoot[m.ID] = true
		}
	}

	for _, c := range removed {
		if c.Kind == vcs.KindRoot {
			if usedRoot[c.ID] {
				continue
			}
			_ = os.RemoveAll(filepath.Join(modsDir, ".root", c.ID))
		} else {
			if usedMods[c.ID] {
				continue
			}
			_ = os.RemoveAll(filepath.Join(modsDir, c.ID))
		}
	}
}

// RestoreCommit takes the active pack back to an earlier checkpoint by APPENDING a new
// commit that recreates its state (forward history is preserved and HEAD never detaches
// — see vcs.Repo.RestoreCommit), then re-deploys so it takes effect immediately. This is
// the per-commit "go back" action; it replaces the old detaching checkout.
func (a *App) RestoreCommit(hash string) error {
	a.mu.Lock()
	repo, err := a.openPackRepoLocked()
	a.mu.Unlock()
	if err != nil {
		return err
	}
	branch, ok, err := repo.RestoreCommit(hash, "")
	if err != nil {
		return err
	}
	if !ok {
		return nil // already at this state
	}
	return a.Checkout(branch) // materialize the restored state via the journaled path
}

// CreateBranchFrom makes a new branch and switches to it. An empty fromRef branches at
// the current HEAD (working tree unchanged); a commit hash branches at that commit and
// materializes its state — both without ever passing through a detached HEAD.
func (a *App) CreateBranchFrom(name, fromRef string) error {
	a.mu.Lock()
	repo, err := a.openPackRepoLocked()
	a.mu.Unlock()
	if err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if strings.TrimSpace(fromRef) == "" {
		return repo.CreateBranch(name) // at HEAD — working tree already matches
	}
	if err := repo.CreateBranchAt(name, strings.TrimSpace(fromRef)); err != nil {
		return err
	}
	return a.Checkout(name) // switch the working tree to the new branch's state
}

// RevertToCommit is a thin alias for RestoreCommit, kept for any older callers.
func (a *App) RevertToCommit(hash string) error { return a.RestoreCommit(hash) }

// SharedRevertWarning lists components that checking out ref would change on disk and
// that are ALSO used by other packs — switching affects those packs too (mods live in
// one shared dir). Empty when the switch is safe. The frontend shows this first.
func (a *App) SharedRevertWarning(ref string) []string {
	a.mu.Lock()
	repo, err := a.openPackRepoLocked()
	activeID := a.profile.ID
	a.mu.Unlock()
	if err != nil {
		return nil
	}

	target := repo.Resolve(ref)
	if target == "" {
		return nil
	}
	diff, err := repo.Diff(repo.Head(), target)
	if err != nil {
		return nil
	}
	// Only content changes touch shared files; state/order changes don't.
	changed := map[string]bool{}
	for _, c := range diff.Components {
		if c.Kind == vcs.KindMod && (c.Change == "content" || c.Change == "removed" || c.Change == "added") {
			changed[c.ID] = true
		}
	}
	if len(changed) == 0 {
		return nil
	}

	// Which changed mods are referenced by another profile?
	var shared []string
	for _, p := range a.store.ListProfiles() {
		if p.ID == activeID {
			continue
		}
		for _, ms := range p.Mods {
			if changed[ms.ID] {
				shared = append(shared, ms.ID)
			}
		}
	}
	return dedupStrings(shared)
}

// applySnapshot rebuilds the active profile from a checked-out snapshot and restores
// each component's provenance record.
func (a *App) applySnapshot(snap vcs.Snapshot) {
	a.mu.Lock()
	defer a.mu.Unlock()

	var mods, root []store.ModState
	for _, c := range snap.Components {
		switch c.Kind {
		case vcs.KindMod:
			mods = append(mods, store.ModState{ID: c.ID, Enabled: c.Enabled})
		case vcs.KindRoot:
			root = append(root, store.ModState{ID: c.ID, Enabled: c.Enabled})
		}
		if c.Meta != nil && a.meta != nil {
			var mm modmeta.Meta
			if json.Unmarshal(c.Meta, &mm) == nil && mm.ID != "" {
				_ = a.meta.Save(mm)
			}
		}
	}
	a.profile.Mods = mods
	a.profile.RootMods = root
	a.profile.Plugins = snap.Plugins
	a.profile.Background = snap.Background
	a.saveProfileLocked()
}

// republishIfActive rewrites the VFS map only when a game session is live, so a
// revert during play takes effect on the next launch/inject without forcing config
// rewrites when we're idle.
func (a *App) republishIfActive() {
	a.vfsMu.Lock()
	active := a.vfsWriter != nil
	a.vfsMu.Unlock()
	if !active {
		return
	}
	if err := a.deployMap(); err != nil {
		fmt.Fprintf(os.Stderr, "warning: republish after revert failed: %v\n", err)
	}
}

// resumeVcsCheckout finishes a checkout interrupted by a crash/reboot. It's a no-op
// when the active pack has no pending checkout journal.
func (a *App) resumeVcsCheckout() {
	a.mu.Lock()
	root := ""
	if a.store != nil {
		root = a.store.Root()
	}
	profID := a.profile.ID
	modsDir := a.cfg.ModsDir
	a.mu.Unlock()
	if root == "" {
		return
	}
	// Avoid creating an empty repo for packs that never used versioning.
	if !fileExists(filepath.Join(root, "packs", profID, "journal.json")) {
		return
	}

	repo, err := vcs.Open(filepath.Join(root, "packs", profID))
	if err != nil {
		return
	}
	ref, jModsDir, ok := repo.PendingCheckout()
	if !ok {
		return
	}
	if jModsDir != "" {
		modsDir = jModsDir
	}
	// Re-resolving the original ref restores branch attachment (not just a detached
	// hash) when the interrupted checkout targeted a branch.
	snap, err := repo.Checkout(modsDir, ref)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: could not resume interrupted revert: %v\n", err)
		return
	}
	a.applySnapshot(snap)
	a.pruneRemovedComponents(snap.Removed, modsDir)
	a.rescan()
	if err := a.reconcileRoot(); err != nil {
		fmt.Fprintf(os.Stderr, "warning: root reconcile after resumed revert failed: %v\n", err)
	}
}

func dedupStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
