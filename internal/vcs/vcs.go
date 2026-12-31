// Package vcs is a content-addressed version-control store for modpacks — "git for
// modpacks". It snapshots a pack's full state (which mods/root-mods are present,
// their files, enable/priority state, plugin load order, background) into immutable
// commits so the heavy trial-and-error of building a pack is reversible.
//
// The model mirrors git, specialized to packs:
//
//   - blob   — one file's bytes, keyed by sha256 (write-once; deduped across commits).
//   - tree   — one component's (mod or root-mod) sorted file list → blob hashes,
//     keyed by its own sha256. An unchanged mod reuses the same tree object, so a
//     commit that only reorders or toggles mods writes almost nothing.
//   - commit — parent + message + time + the per-commit component STATE
//     (enabled/priority/provenance) referencing content-tree hashes, plus plugin
//     order and background.
//
// A repo lives at <root>/packs/<profileId>/:
//
//	objects/ab/<sha256…>   immutable blobs and tree objects
//	commits/<sha256…>.json commit objects
//	refs/HEAD              current commit hash (empty on a fresh repo)
//	index.json            stat cache (path,size,mtime → blob hash) for fast re-commit
//	journal.json          checkout-in-progress marker for crash recovery
//
// The store is crash-safe by construction: blobs/objects are written to a temp file
// and renamed only after their hash is verified, so a partial write never becomes a
// valid object. Checkout is journaled and idempotent (see checkout.go).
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
	"sort"
	"time"
)

// Component kinds.
const (
	KindMod  = "mod"
	KindRoot = "root"
)

// FileRec is one file inside a component's content tree.
type FileRec struct {
	Path string `json:"path"` // slash-separated, relative to the component dir
	Hash string `json:"hash"` // sha256 hex of the file's bytes (= blob id)
	Size int64  `json:"size"`
}

// ContentTree is the immutable, content-addressed snapshot of one component's files.
// Its object hash is the "tree hash" used for dedup — identical files ⇒ identical
// tree ⇒ no new object.
type ContentTree struct {
	Kind  string    `json:"kind"`
	ID    string    `json:"id"`
	Files []FileRec `json:"files"`
}

// CommitComponent is one component's place in a commit: its per-commit state plus a
// reference to its content tree. State (enabled/priority) lives here, not in the
// tree, so toggling/reordering doesn't churn content objects.
type CommitComponent struct {
	Kind     string          `json:"kind"`
	ID       string          `json:"id"`
	Enabled  bool            `json:"enabled"`
	Priority int             `json:"priority"`
	Meta     json.RawMessage `json:"meta,omitempty"` // opaque provenance (modmeta.Meta)
	Content  string          `json:"content"`        // hash of the ContentTree object
}

// Commit is one immutable pack snapshot.
type Commit struct {
	Parent     string            `json:"parent,omitempty"`
	Message    string            `json:"message"`
	Time       time.Time         `json:"time"`
	Components []CommitComponent `json:"components"`
	Plugins    []string          `json:"plugins"`
	Background string            `json:"background,omitempty"`
}

// CommitInfo is a commit plus its hash, for listing/UI.
type CommitInfo struct {
	Hash    string    `json:"hash"`
	Parent  string    `json:"parent"`
	Message string    `json:"message"`
	Time    time.Time `json:"time"`
}

// ComponentSpec describes one component to snapshot: its identity, state, and the
// absolute source directory whose files should be captured.
type ComponentSpec struct {
	Kind     string
	ID       string
	Enabled  bool
	Priority int
	Meta     json.RawMessage
	Dir      string // absolute source dir on disk
}

// SnapshotSpec is the full working-tree state to commit.
type SnapshotSpec struct {
	Message    string
	Components []ComponentSpec
	Plugins    []string
	Background string
}

// Repo is an open modpack repository.
type Repo struct {
	dir   string
	index map[string]indexRec // abs path -> stat cache
}

type indexRec struct {
	Size    int64  `json:"size"`
	ModNano int64  `json:"mtime"`
	Hash    string `json:"hash"`
}

// Open opens (creating if needed) the repo rooted at dir.
func Open(dir string) (*Repo, error) {
	for _, sub := range []string{"objects", "commits", filepath.Join("refs", "heads")} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return nil, err
		}
	}
	r := &Repo{dir: dir, index: map[string]indexRec{}}
	r.loadIndex()
	r.migrateLegacyHEAD()
	r.ensureHEAD()
	return r, nil
}

// Dir returns the repo's root directory.
func (r *Repo) Dir() string { return r.dir }

// ── object store ───────────────────────────────────────────────────────────────

func (r *Repo) objectPath(hash string) string {
	return filepath.Join(r.dir, "objects", hash[:2], hash[2:])
}

func (r *Repo) hasObject(hash string) bool {
	_, err := os.Stat(r.objectPath(hash))
	return err == nil
}

// writeObject stores data as a content-addressed object (no-op if it already
// exists) and returns its sha256 hex hash.
func (r *Repo) writeObject(data []byte) (string, error) {
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	dst := r.objectPath(hash)
	if r.hasObject(hash) {
		return hash, nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	if err := writeAtomic(dst, data, 0o644); err != nil {
		return "", err
	}
	return hash, nil
}

func (r *Repo) readObject(hash string) ([]byte, error) {
	return os.ReadFile(r.objectPath(hash))
}

// ensureBlob streams the file at absPath into the object store while hashing it, and
// returns its blob hash and size. A stat-cache hit (same size+mtime) skips reading
// the file entirely — essential for multi-GB archives across repeated commits.
func (r *Repo) ensureBlob(absPath string, info fs.FileInfo) (string, int64, error) {
	if rec, ok := r.index[absPath]; ok && rec.Size == info.Size() && rec.ModNano == info.ModTime().UnixNano() && r.hasObject(rec.Hash) {
		return rec.Hash, rec.Size, nil
	}

	src, err := os.Open(absPath)
	if err != nil {
		return "", 0, err
	}
	defer src.Close()

	tmp, err := os.CreateTemp(filepath.Join(r.dir, "objects"), "blob-*.tmp")
	if err != nil {
		return "", 0, err
	}
	tmpName := tmp.Name()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), src)
	closeErr := tmp.Close()
	if err != nil {
		os.Remove(tmpName)
		return "", 0, err
	}
	if closeErr != nil {
		os.Remove(tmpName)
		return "", 0, closeErr
	}

	hash := hex.EncodeToString(h.Sum(nil))
	dst := r.objectPath(hash)
	if r.hasObject(hash) {
		os.Remove(tmpName)
	} else {
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			os.Remove(tmpName)
			return "", 0, err
		}
		if err := os.Rename(tmpName, dst); err != nil {
			os.Remove(tmpName)
			return "", 0, err
		}
	}

	r.index[absPath] = indexRec{Size: info.Size(), ModNano: info.ModTime().UnixNano(), Hash: hash}
	return hash, n, nil
}

// ── stat-cache index ───────────────────────────────────────────────────────────

func (r *Repo) indexPath() string { return filepath.Join(r.dir, "index.json") }

func (r *Repo) loadIndex() {
	data, err := os.ReadFile(r.indexPath())
	if err != nil {
		return
	}
	_ = json.Unmarshal(data, &r.index)
}

func (r *Repo) saveIndex() error {
	data, err := json.Marshal(r.index)
	if err != nil {
		return err
	}
	return writeAtomic(r.indexPath(), data, 0o644)
}

// ── commits ────────────────────────────────────────────────────────────────────

func (r *Repo) commitPath(hash string) string {
	return filepath.Join(r.dir, "commits", hash+".json")
}

// ReadCommit loads a commit object by hash.
func (r *Repo) ReadCommit(hash string) (Commit, error) {
	var c Commit
	data, err := os.ReadFile(r.commitPath(hash))
	if err != nil {
		return c, err
	}
	err = json.Unmarshal(data, &c)
	return c, err
}

// ReadContentTree loads a content-tree object by hash.
func (r *Repo) ReadContentTree(hash string) (ContentTree, error) {
	var t ContentTree
	data, err := r.readObject(hash)
	if err != nil {
		return t, err
	}
	err = json.Unmarshal(data, &t)
	return t, err
}

// Commit snapshots spec into a new commit on the current branch and advances it. If
// the result matches HEAD's state (same content, state, order, plugins, background),
// no commit is created and ok=false ("nothing to commit"). Committing while HEAD is
// detached is refused so checkpoints can't be orphaned — create a branch first.
func (r *Repo) Commit(spec SnapshotSpec) (info CommitInfo, ok bool, err error) {
	parent := r.Head()
	branch := r.CurrentBranch()
	if branch == "" {
		if parent != "" {
			return CommitInfo{}, false, fmt.Errorf("detached: create a branch before committing")
		}
		branch = DefaultBranch // first commit in a fresh repo
	}

	comps, err := r.buildComponents(spec.Components)
	if err != nil {
		return CommitInfo{}, false, err
	}

	c := Commit{
		Parent:     parent,
		Message:    spec.Message,
		Time:       time.Now(),
		Components: comps,
		Plugins:    append([]string(nil), spec.Plugins...),
		Background: spec.Background,
	}

	// No-op detection: compare the new state to the parent's, ignoring time/message.
	if parent != "" {
		if prev, perr := r.ReadCommit(parent); perr == nil && sameState(prev, c) {
			return CommitInfo{}, false, nil
		}
	}

	if err := r.saveIndex(); err != nil {
		return CommitInfo{}, false, err
	}

	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return CommitInfo{}, false, err
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	if err := writeAtomic(r.commitPath(hash), data, 0o644); err != nil {
		return CommitInfo{}, false, err
	}
	if err := r.setBranch(branch, hash); err != nil {
		return CommitInfo{}, false, err
	}
	if err := r.setHEADToBranch(branch); err != nil {
		return CommitInfo{}, false, err
	}
	return CommitInfo{Hash: hash, Parent: parent, Message: c.Message, Time: c.Time}, true, nil
}

// RestoreCommit appends a new commit to the current branch that recreates the pack state
// of the commit named by ref (its files, load order, background, enable/priority).
// "Going back" to an old checkpoint is therefore append-only: forward history is kept
// and HEAD never detaches. It is metadata-only — the target's content trees already
// exist, so no blobs are written — and it does NOT touch the working tree; the caller
// checks out the returned branch to materialize it. ok=false when the target already
// equals the current state (nothing to restore).
func (r *Repo) RestoreCommit(ref, message string) (branch string, ok bool, err error) {
	target := r.Resolve(ref)
	if target == "" {
		return "", false, fmt.Errorf("unknown branch or commit %q", ref)
	}
	branch = r.CurrentBranch()
	if branch == "" {
		return "", false, fmt.Errorf("cannot restore from a detached HEAD; create a branch first")
	}
	head := r.Head()
	tc, err := r.ReadCommit(target)
	if err != nil {
		return "", false, err
	}
	if message == "" {
		message = "Restore to " + shortHash(target)
		if tc.Message != "" {
			message += " — " + tc.Message
		}
	}
	c := Commit{
		Parent:     head,
		Message:    message,
		Time:       time.Now(),
		Components: tc.Components,
		Plugins:    tc.Plugins,
		Background: tc.Background,
	}
	if head != "" {
		if prev, perr := r.ReadCommit(head); perr == nil && sameState(prev, c) {
			return branch, false, nil // already at this state
		}
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return "", false, err
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	if err := writeAtomic(r.commitPath(hash), data, 0o644); err != nil {
		return "", false, err
	}
	if err := r.setBranch(branch, hash); err != nil {
		return "", false, err
	}
	return branch, true, nil
}

func shortHash(h string) string {
	if len(h) > 7 {
		return h[:7]
	}
	return h
}

// buildComponents hashes each component's files (via the stat cache), writes the
// blobs and content-tree objects, and returns the per-commit component records.
func (r *Repo) buildComponents(specs []ComponentSpec) ([]CommitComponent, error) {
	out := make([]CommitComponent, 0, len(specs))
	for _, s := range specs {
		treeHash, _, err := r.componentTree(s, true)
		if err != nil {
			return nil, err
		}
		out = append(out, CommitComponent{
			Kind: s.Kind, ID: s.ID, Enabled: s.Enabled, Priority: s.Priority,
			Meta: s.Meta, Content: treeHash,
		})
	}
	sortComponents(out)
	return out, nil
}

// componentTree computes a component's content-tree hash. When write is true it also
// stores the blobs and the tree object (for a real commit); when false it only hashes
// (for a fast working-tree Status, leaving the object store untouched).
func (r *Repo) componentTree(s ComponentSpec, write bool) (hash string, files []FileRec, err error) {
	files, err = r.snapshotDir(s.Kind, s.ID, s.Dir, write)
	if err != nil {
		return "", nil, err
	}
	tree := ContentTree{Kind: s.Kind, ID: s.ID, Files: files}
	data, err := json.Marshal(tree)
	if err != nil {
		return "", nil, err
	}
	if write {
		h, werr := r.writeObject(data)
		return h, files, werr
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), files, nil
}

func sortComponents(comps []CommitComponent) {
	sort.SliceStable(comps, func(i, j int) bool {
		if comps[i].Kind != comps[j].Kind {
			return comps[i].Kind < comps[j].Kind
		}
		return comps[i].Priority < comps[j].Priority
	})
}

// snapshotDir walks a component's source dir and returns a sorted FileRec list
// (deterministic so identical content yields an identical tree). When write is true,
// each file's bytes are stored as a blob; otherwise only its hash is computed.
func (r *Repo) snapshotDir(kind, id, dir string, write bool) ([]FileRec, error) {
	var files []FileRec
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return ierr
		}
		var hash string
		var size int64
		var berr error
		if write {
			hash, size, berr = r.ensureBlob(p, info)
		} else {
			hash, size, berr = r.fileHash(p, info)
		}
		if berr != nil {
			return berr
		}
		rel, rerr := filepath.Rel(dir, p)
		if rerr != nil {
			return rerr
		}
		files = append(files, FileRec{Path: filepath.ToSlash(rel), Hash: hash, Size: size})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("snapshot %s/%s: %w", kind, id, err)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

// fileHash returns a file's blob hash via the stat cache, computing it (read-only,
// no blob written) on a cache miss. Used by Status so a mere working-tree comparison
// doesn't bloat the object store with content that may never be committed.
func (r *Repo) fileHash(absPath string, info fs.FileInfo) (string, int64, error) {
	if rec, ok := r.index[absPath]; ok && rec.Size == info.Size() && rec.ModNano == info.ModTime().UnixNano() {
		return rec.Hash, rec.Size, nil
	}
	f, err := os.Open(absPath)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	hash := hex.EncodeToString(h.Sum(nil))
	r.index[absPath] = indexRec{Size: info.Size(), ModNano: info.ModTime().UnixNano(), Hash: hash}
	return hash, n, nil
}

// Log returns commits from HEAD back to the root, newest first.
func (r *Repo) Log() ([]CommitInfo, error) {
	var out []CommitInfo
	seen := map[string]bool{}
	for h := r.Head(); h != "" && !seen[h]; {
		seen[h] = true
		c, err := r.ReadCommit(h)
		if err != nil {
			break // a missing ancestor truncates history rather than failing the list
		}
		out = append(out, CommitInfo{Hash: h, Parent: c.Parent, Message: c.Message, Time: c.Time})
		h = c.Parent
	}
	return out, nil
}

// sameState reports whether two commits describe the same pack state (ignoring
// message and time) — used to suppress empty commits.
func sameState(a, b Commit) bool {
	if a.Background != b.Background || len(a.Plugins) != len(b.Plugins) || len(a.Components) != len(b.Components) {
		return false
	}
	for i := range a.Plugins {
		if a.Plugins[i] != b.Plugins[i] {
			return false
		}
	}
	for i := range a.Components {
		x, y := a.Components[i], b.Components[i]
		if x.Kind != y.Kind || x.ID != y.ID || x.Enabled != y.Enabled || x.Priority != y.Priority || x.Content != y.Content {
			return false
		}
	}
	return true
}

// ── shared helpers ───────────────────────────────────────────────────────────────

// writeAtomic writes data to path via a temp file + rename in the same directory.
func writeAtomic(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
