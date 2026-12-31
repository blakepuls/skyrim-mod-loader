// Package rootmods manages files that belong in the game ROOT (next to
// SkyrimSE.exe) rather than under Data — ENB, ReShade, preloaders, .asi plugins,
// crash loggers. These load before/outside the VFS hook, so they can't be
// virtualized; instead we physically deploy them and track every file we place
// in a manifest so the game root can always be restored to vanilla.
//
// Items live under <modsDir>\.root\<id>\ mirroring the game-root layout. Deploy
// is copy-based with sync-back: when a deployed file is removed, any in-place
// edits (e.g. enbseries.ini tuned via the in-game GUI) are copied back to the
// source first, so tuning survives a disable/enable cycle.
package rootmods

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	manifestName = ".sml-root-manifest.json"
	journalName  = ".sml-root-journal.json"
	backupDir    = ".sml-root-backup"
)

// Item is one installed root mod (a folder under .root\).
type Item struct {
	ID    string   `json:"id"`    // folder name (stable identifier)
	Name  string   `json:"name"`  // display name
	Path  string   `json:"-"`     // absolute path to the item root
	Files []string `json:"files"` // root-relative paths, forward-slash, on-disk casing
}

// DeployedFile records one file we copied into the game root.
type DeployedFile struct {
	Rel      string `json:"rel"`      // path relative to game root (forward slash)
	Src      string `json:"src"`      // absolute source path it was copied from
	Owner    string `json:"owner"`    // item ID that placed it
	BackedUp bool   `json:"backedUp"` // a pre-existing (vanilla/foreign) file was shadowed and saved
}

// Manifest is the on-disk record of everything we deployed into the game root.
type Manifest struct {
	Deployed []DeployedFile `json:"deployed"`
}

// Scan lists the root items under rootDir (typically <modsDir>\.root). Missing
// rootDir is not an error — it returns an empty list.
func Scan(rootDir string) ([]Item, error) {
	entries, err := os.ReadDir(rootDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var items []Item
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		root := filepath.Join(rootDir, e.Name())
		items = append(items, Item{
			ID:    e.Name(),
			Name:  e.Name(),
			Path:  root,
			Files: listFiles(root),
		})
	}
	sort.Slice(items, func(i, j int) bool {
		return strings.ToLower(items[i].ID) < strings.ToLower(items[j].ID)
	})
	return items, nil
}

// listFiles returns all files under root as forward-slash relative paths.
func listFiles(root string) []string {
	var files []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if rel, rerr := filepath.Rel(root, path); rerr == nil {
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(files)
	return files
}

// rootSignalFiles are filenames whose presence at an archive's top level marks
// it as game-root content (a proxy DLL, ENB/ReShade config, preloader).
var rootSignalFiles = map[string]bool{
	"d3d11.dll": true, "d3d9.dll": true, "dxgi.dll": true,
	"d3dcompiler_46e.dll": true, "d3dcompiler_42.dll": true,
	"version.dll": true, "winhttp.dll": true, "binkw64.dll": true,
	"iphlpapi.dll": true, "enbseries.ini": true, "enblocal.ini": true,
	"reshade.ini": true, "reshadepreset.ini": true, "dxvk.conf": true,
}

// rootSignalDirs are top-level folders that mark an archive as game-root content.
var rootSignalDirs = map[string]bool{
	"enbseries": true, "reshade-shaders": true, "reshade-presets": true,
	"reshadepresets": true, "enbcache": true,
}

// IsRootArchive reports whether an archive's entries look like game-root content
// (ENB/ReShade/preloader/.asi) rather than a Data-layout mod. Entry names use
// either slash; a single common wrapper folder is looked through.
func IsRootArchive(names []string) bool {
	prefix := commonTopFolder(names)
	for _, n := range names {
		rel := filepath.ToSlash(n)
		if prefix != "" {
			if !strings.HasPrefix(strings.ToLower(rel), strings.ToLower(prefix)) {
				continue
			}
			rel = rel[len(prefix):]
		}
		rel = strings.TrimPrefix(rel, "/")
		if rel == "" {
			continue
		}
		lower := strings.ToLower(rel)
		top := lower
		if i := strings.IndexByte(lower, '/'); i >= 0 {
			top = lower[:i]
		}
		// A top-level signal directory.
		if strings.Contains(lower, "/") {
			if rootSignalDirs[top] {
				return true
			}
			continue
		}
		// A top-level signal file or an .asi plugin.
		if rootSignalFiles[top] || strings.HasSuffix(top, ".asi") {
			return true
		}
	}
	return false
}

// commonTopFolder returns the single top-level folder shared by every entry, or
// "" if entries live at the archive root.
func commonTopFolder(names []string) string {
	prefix := ""
	for i, n := range names {
		s := filepath.ToSlash(n)
		idx := strings.IndexByte(s, '/')
		if idx < 0 {
			return ""
		}
		top := s[:idx+1]
		if i == 0 {
			prefix = top
		} else if !strings.EqualFold(prefix, top) {
			return ""
		}
	}
	return prefix
}

// deployOp is one planned file deployment in a reconcile journal.
type deployOp struct {
	Rel           string `json:"rel"`
	Src           string `json:"src"`
	Owner         string `json:"owner"`
	BackedUp      bool   `json:"backedUp"`      // final manifest flag for this file
	PerformBackup bool   `json:"performBackup"` // move a pre-existing file into backup first
}

// journal is the full intent of one reconcile, written to disk BEFORE any mutation
// so an interrupted reconcile (crash/reboot) can be replayed to completion. Every
// step is idempotent, so replaying a partially-applied journal is safe.
type journal struct {
	Removals []DeployedFile `json:"removals"` // previously-deployed files to undeploy
	Deploys  []deployOp     `json:"deploys"`  // files to (re)deploy
	Result   Manifest       `json:"result"`   // manifest to commit once applied
}

// Reconcile makes the game root match the union of enabled items' files (in the
// given order — later items win collisions). It copies enabled files in (backing
// up any pre-existing vanilla/foreign file it shadows), and removes files we
// previously deployed that are no longer wanted (syncing in-place edits back to
// their source first, then restoring any backup). It returns the new manifest.
//
// The work is journaled before it starts and the journal is replayed on entry if a
// previous reconcile was interrupted, so the game root self-heals after a crash.
func Reconcile(gameRoot string, enabled []Item) (Manifest, error) {
	// Resume any interrupted reconcile first so disk + manifest are consistent
	// before we plan a new one.
	if j, ok := loadJournal(gameRoot); ok {
		if err := applyJournal(gameRoot, j); err != nil {
			return Manifest{}, err
		}
	}

	old, _ := loadManifest(gameRoot)
	oldByRel := make(map[string]DeployedFile, len(old.Deployed))
	for _, d := range old.Deployed {
		oldByRel[strings.ToLower(d.Rel)] = d
	}

	// Desired state: rel(lower) -> source absolute path + owner + cased rel.
	type want struct{ src, owner, rel string }
	desired := make(map[string]want)
	for _, it := range enabled {
		for _, f := range it.Files {
			desired[strings.ToLower(f)] = want{
				src:   filepath.Join(it.Path, filepath.FromSlash(f)),
				owner: it.ID,
				rel:   f,
			}
		}
	}

	var j journal
	// Plan removals: previously-deployed files no longer desired.
	for relLower, df := range oldByRel {
		if _, ok := desired[relLower]; ok {
			continue
		}
		j.Removals = append(j.Removals, df)
	}

	// Plan deploys. The backup decision is computed from the CURRENT (pre-mutation)
	// disk state and frozen into the journal, so a replay never re-inspects the
	// already-mutated root and mistakes our own file for a vanilla one.
	for relLower, w := range desired {
		dst := filepath.Join(gameRoot, filepath.FromSlash(w.rel))
		backedUp, performBackup := false, false
		if prev, ok := oldByRel[relLower]; ok {
			backedUp = prev.BackedUp // already managed — keep its backup state
		} else if pathExists(dst) {
			// A pre-existing vanilla/foreign file — preserve it before shadowing.
			backedUp, performBackup = true, true
		}
		j.Deploys = append(j.Deploys, deployOp{
			Rel: w.rel, Src: w.src, Owner: w.owner, BackedUp: backedUp, PerformBackup: performBackup,
		})
		j.Result.Deployed = append(j.Result.Deployed, DeployedFile{
			Rel: w.rel, Src: w.src, Owner: w.owner, BackedUp: backedUp,
		})
	}
	sort.Slice(j.Result.Deployed, func(a, b int) bool {
		return strings.ToLower(j.Result.Deployed[a].Rel) < strings.ToLower(j.Result.Deployed[b].Rel)
	})

	if err := saveJournal(gameRoot, j); err != nil {
		return Manifest{}, err
	}
	if err := applyJournal(gameRoot, j); err != nil {
		return Manifest{}, err
	}
	return j.Result, nil
}

// applyJournal executes a reconcile journal (idempotently) and, on success, commits
// the result manifest and clears the journal. Safe to call repeatedly on the same
// journal — every step tolerates having already run.
func applyJournal(gameRoot string, j journal) error {
	for _, df := range j.Removals {
		if err := undeployFile(gameRoot, df); err != nil {
			return err
		}
	}
	for _, op := range j.Deploys {
		if op.PerformBackup {
			if err := backupFile(gameRoot, op.Rel); err != nil {
				return err
			}
		}
		dst := filepath.Join(gameRoot, filepath.FromSlash(op.Rel))
		if err := copyIfChanged(op.Src, dst); err != nil {
			return err
		}
	}
	if err := saveManifest(gameRoot, j.Result); err != nil {
		return err
	}
	return clearJournal(gameRoot)
}

// RestoreVanilla removes every managed file and restores backups, leaving the
// game root as it was before any root mod was deployed.
func RestoreVanilla(gameRoot string) error {
	_, err := Reconcile(gameRoot, nil)
	return err
}

// undeployFile removes one previously-deployed file: sync any in-place edits back
// to the source, delete it from the game root, then restore a backup if we made
// one and prune emptied parent directories.
func undeployFile(gameRoot string, df DeployedFile) error {
	dst := filepath.Join(gameRoot, filepath.FromSlash(df.Rel))
	bak := filepath.Join(gameRoot, backupDir, filepath.FromSlash(df.Rel))

	// Idempotent replay guard: if this file shadowed a vanilla original (BackedUp)
	// and the backup is already gone, a prior pass already finished undeploying it —
	// the file now at dst is the restored original, and re-running (sync-back) would
	// corrupt the mod source and lose the original. Treat as done.
	if df.BackedUp && !pathExists(bak) {
		return nil
	}

	// Sync-back: if the source still exists and the deployed copy was edited in
	// place, copy the edits back so tuning (e.g. enbseries.ini) survives.
	if df.Src != "" && pathExists(df.Src) && pathExists(dst) {
		if same, _ := sameContent(dst, df.Src); !same {
			if err := copyFile(dst, df.Src); err != nil {
				return err
			}
		}
	}

	if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
		return err
	}

	if df.BackedUp {
		if pathExists(bak) {
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			if err := os.Rename(bak, dst); err != nil {
				// Cross-issue fallback: copy then remove.
				if cerr := copyFile(bak, dst); cerr != nil {
					return cerr
				}
				_ = os.Remove(bak)
			}
		}
	}
	pruneEmptyDirs(filepath.Dir(dst), gameRoot)
	return nil
}

// backupFile moves an existing game-root file into the backup dir so it can be
// restored verbatim when the shadowing root mod is removed. Idempotent on replay:
// if the backup already exists (we ran before) or the source is gone, it's a no-op,
// so a partially-applied journal never double-backs-up or shadows our own file.
func backupFile(gameRoot, rel string) error {
	src := filepath.Join(gameRoot, filepath.FromSlash(rel))
	bak := filepath.Join(gameRoot, backupDir, filepath.FromSlash(rel))
	if pathExists(bak) {
		return nil // already backed up on a prior pass
	}
	if !pathExists(src) {
		return nil // nothing to preserve (replay after our file was already copied)
	}
	if err := os.MkdirAll(filepath.Dir(bak), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, bak); err != nil {
		if cerr := copyFile(src, bak); cerr != nil {
			return cerr
		}
		return os.Remove(src)
	}
	return nil
}

// ── journal IO ────────────────────────────────────────────────────────────────

func journalPath(gameRoot string) string { return filepath.Join(gameRoot, journalName) }

func saveJournal(gameRoot string, j journal) error {
	data, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	p := journalPath(gameRoot)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func loadJournal(gameRoot string) (journal, bool) {
	data, err := os.ReadFile(journalPath(gameRoot))
	if err != nil {
		return journal{}, false
	}
	var j journal
	if json.Unmarshal(data, &j) != nil {
		return journal{}, false
	}
	return j, true
}

func clearJournal(gameRoot string) error {
	err := os.Remove(journalPath(gameRoot))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// ── manifest IO ───────────────────────────────────────────────────────────────

func manifestPath(gameRoot string) string { return filepath.Join(gameRoot, manifestName) }

func loadManifest(gameRoot string) (Manifest, error) {
	var m Manifest
	data, err := os.ReadFile(manifestPath(gameRoot))
	if err != nil {
		return m, err
	}
	err = json.Unmarshal(data, &m)
	return m, err
}

func saveManifest(gameRoot string, m Manifest) error {
	if len(m.Deployed) == 0 {
		err := os.Remove(manifestPath(gameRoot))
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(manifestPath(gameRoot), data, 0o644)
}

// LoadManifest exposes the current deploy manifest (for UI classification).
func LoadManifest(gameRoot string) Manifest {
	m, _ := loadManifest(gameRoot)
	return m
}

// ── file helpers ──────────────────────────────────────────────────────────────

func pathExists(p string) bool { _, err := os.Stat(p); return err == nil }

func copyIfChanged(src, dst string) error {
	if same, _ := sameContent(src, dst); same {
		return nil
	}
	return copyFile(src, dst)
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// sameContent reports whether two files have identical size and SHA-1. A missing
// file is "not same".
func sameContent(a, b string) (bool, error) {
	ai, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	bi, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	if ai.Size() != bi.Size() {
		return false, nil
	}
	ah, err := hashFile(a)
	if err != nil {
		return false, err
	}
	bh, err := hashFile(b)
	if err != nil {
		return false, err
	}
	return ah == bh, nil
}

func hashFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha1.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// pruneEmptyDirs removes dir and empty parents up to (but not including) stop.
func pruneEmptyDirs(dir, stop string) {
	stop = filepath.Clean(stop)
	for {
		dir = filepath.Clean(dir)
		if dir == stop || len(dir) <= len(stop) {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) > 0 {
			return
		}
		if os.Remove(dir) != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}
