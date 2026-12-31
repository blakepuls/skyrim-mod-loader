package modinstall

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Kind classifies a dropped archive.
type Kind string

const (
	KindSimple Kind = "simple" // contents mirror the Data layout — extract as-is
	KindFomod  Kind = "fomod"  // ships a fomod/ installer with options
)

// tempExtractPrefix names the temp dirs the native installers extract into.
// Centralized so SweepTempExtracts can find and delete orphans left behind when
// a prior install was killed before its deferred cleanup ran (e.g. the process
// was terminated mid-extract by an out-of-memory storm).
const tempExtractPrefix = "sml-extract-"

// Progress is a fine-grained status update during an install, surfaced to the
// UI so you can see exactly what the installer is doing.
type Progress struct {
	Phase   string `json:"phase"`   // inspect | plan | extract | done
	Message string `json:"message"` // detail (e.g. the file being written)
	Current int    `json:"current"`
	Total   int    `json:"total"`
}

// ProgressFunc receives Progress updates. nil is fine (no reporting).
type ProgressFunc func(Progress)

func (f ProgressFunc) emit(p Progress) {
	if f != nil {
		f(p)
	}
}

// Inspection is the result of looking inside a dropped archive.
type Inspection struct {
	Kind        Kind         `json:"kind"`
	SuggestedID string       `json:"suggestedId"` // mod folder name we'll use
	Fomod       *FomodConfig `json:"fomod,omitempty"`
}

// Inspect opens the archive and decides whether it's a simple or FOMOD mod.
func Inspect(archivePath string) (*Inspection, error) {
	// Fast path: list + (for FOMOD) read only the config via native 7z, which
	// avoids decompressing the solid block just to peek at ModuleConfig.xml. On
	// any failure we fall through to the pure-Go path below.
	if sevenZipPath() != "" && isArchiveFile(archivePath) {
		if insp, err := inspectNative(archivePath); err == nil {
			return insp, nil
		}
	}

	a, err := openArchive(archivePath)
	if err != nil {
		return nil, err
	}
	defer a.Close()

	insp := &Inspection{SuggestedID: archiveModName(archivePath)}

	if cfgEntry := findFomodConfig(a.names()); cfgEntry != "" {
		rc, err := a.open(cfgEntry)
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		cfg, err := parseFomod(rc)
		if err != nil {
			return nil, err
		}
		resolveImages(cfg, fomodRoot(cfgEntry), a.names())
		insp.Kind = KindFomod
		insp.Fomod = cfg
		return insp, nil
	}

	insp.Kind = KindSimple
	return insp, nil
}

// inspectNative classifies an archive using native 7z: list names (metadata
// only), and if it's a FOMOD, stream just ModuleConfig.xml to parse it.
func inspectNative(archivePath string) (*Inspection, error) {
	names, err := sevenList(archivePath)
	if err != nil {
		return nil, err
	}
	insp := &Inspection{SuggestedID: archiveModName(archivePath)}

	cfgEntry := findFomodConfig(names)
	if cfgEntry == "" {
		insp.Kind = KindSimple
		return insp, nil
	}
	data, err := sevenCat(archivePath, cfgEntry)
	if err != nil {
		return nil, err
	}
	cfg, err := parseFomod(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	resolveImages(cfg, fomodRoot(cfgEntry), names)
	insp.Kind = KindFomod
	insp.Fomod = cfg
	return insp, nil
}

// InstallSimple extracts the whole archive (stripping a single wrapper folder)
// into a new mod folder under modsDir. Returns the created folder path.
func InstallSimple(archivePath, modsDir string, prog ProgressFunc) (string, error) {
	if sevenZipPath() != "" && isArchiveFile(archivePath) {
		return installSimpleNative(archivePath, modsDir, prog)
	}
	a, err := openArchive(archivePath)
	if err != nil {
		return "", err
	}
	defer a.Close()
	return installSimpleFrom(a, archiveModName(archivePath), modsDir, prog)
}

// installSimpleNative extracts the archive once with native 7z into a temp dir,
// then runs the ordinary directory engine over it (a fast file copy). The temp
// dir is always removed.
func installSimpleNative(archivePath, modsDir string, prog ProgressFunc) (string, error) {
	tmp, err := os.MkdirTemp("", tempExtractPrefix)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	if err := sevenExtractAll(archivePath, tmp, prog); err != nil {
		return "", err
	}
	a, err := openDir(tmp)
	if err != nil {
		return "", err
	}
	defer a.Close()
	return installSimpleFrom(a, archiveModName(archivePath), modsDir, prog)
}

func installSimpleFrom(a archive, modName, modsDir string, prog ProgressFunc) (string, error) {
	names := a.names()
	if len(names) == 0 {
		return "", fmt.Errorf("archive is empty")
	}
	prefix := rootPrefix(names)

	modDir := uniqueDir(modsDir, modName)
	if err := os.MkdirAll(modDir, 0o755); err != nil {
		return "", err
	}

	// Extract in ARCHIVE order (not sorted): for a solid .7z the decompressor
	// streams sequentially, which is O(n). Random order would re-seek from the
	// block start on every file → O(n²) and effectively hangs on big mods.
	total := len(names)
	for i, n := range names {
		rel := n
		if prefix != "" {
			if !strings.HasPrefix(strings.ToLower(n), strings.ToLower(prefix)) {
				continue
			}
			rel = n[len(prefix):]
		}
		if rel == "" {
			continue
		}
		dst, err := safeJoin(modDir, rel)
		if err != nil {
			continue
		}
		prog.emit(Progress{Phase: "extract", Message: rel, Current: i + 1, Total: total})
		if err := writeEntry(a, n, dst); err != nil {
			os.RemoveAll(modDir)
			return "", err
		}
	}
	return modDir, nil
}

// InstallFolder copies a dropped mod folder into modsDir as a new mod. If the
// folder just wraps a single subfolder of real content, that wrapper is kept
// (the folder name becomes the mod name).
func InstallFolder(srcDir, modsDir string, prog ProgressFunc) (string, error) {
	info, err := os.Stat(srcDir)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("not a folder: %s", srcDir)
	}
	base := sanitize(filepath.Base(srcDir))
	if base == "" {
		base = "Mod"
	}
	modDir := uniqueDir(modsDir, base)
	if err := copyTree(srcDir, modDir, prog); err != nil {
		os.RemoveAll(modDir)
		return "", err
	}
	return modDir, nil
}

// CopyTree recursively copies src into dst, emitting per-file progress. Exported
// for the mods-folder migration, which reuses the same copy-with-progress path
// as a mod install.
func CopyTree(src, dst string, prog ProgressFunc) error { return copyTree(src, dst, prog) }

func copyTree(src, dst string, prog ProgressFunc) error {
	// Count files first so we can report a real total.
	total := 0
	_ = filepath.WalkDir(src, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			total++
		}
		return nil
	})
	i := 0
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		out, err := os.Create(target)
		if err != nil {
			return err
		}
		defer out.Close()
		i++
		prog.emit(Progress{Phase: "extract", Message: norm(rel), Current: i, Total: total})
		_, err = io.Copy(out, in)
		return err
	})
}

// InstallFomod runs the FOMOD engine with the user's selected plugin IDs and
// extracts the resulting file set into a new mod folder under modsDir.
func InstallFomod(archivePath, modsDir string, selectedIDs []string, prog ProgressFunc) (string, error) {
	if sevenZipPath() != "" && isArchiveFile(archivePath) {
		return installFomodNative(archivePath, modsDir, selectedIDs, prog)
	}
	a, err := openArchive(archivePath)
	if err != nil {
		return "", err
	}
	defer a.Close()
	return installFomodFrom(a, archiveModName(archivePath), modsDir, selectedIDs, prog)
}

// installFomodNative extracts the whole archive once with native 7z into a temp
// dir, then runs the FOMOD engine over it (resolving the selection is a fast
// file copy). This extracts unselected options too, but the native extract is so
// much faster than pure-Go that it still wins. The temp dir is always removed.
func installFomodNative(archivePath, modsDir string, selectedIDs []string, prog ProgressFunc) (string, error) {
	tmp, err := os.MkdirTemp("", tempExtractPrefix)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	if err := sevenExtractAll(archivePath, tmp, prog); err != nil {
		return "", err
	}
	a, err := openDir(tmp)
	if err != nil {
		return "", err
	}
	defer a.Close()
	return installFomodFrom(a, archiveModName(archivePath), modsDir, selectedIDs, prog)
}

// SweepTempExtracts removes orphaned extraction temp dirs left in the system
// temp dir by installs that never reached their deferred os.RemoveAll — e.g. the
// process was killed mid-extract. It returns the number of dirs removed. Call it
// at startup: no install is running yet, so any tempExtractPrefix dir is stale
// and safe to delete. Best-effort; a failure to remove one entry is skipped.
func SweepTempExtracts() (int, error) { return sweepExtracts(os.TempDir()) }

func sweepExtracts(dir string) (int, error) {
	matches, err := filepath.Glob(filepath.Join(dir, tempExtractPrefix+"*"))
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, m := range matches {
		fi, serr := os.Stat(m)
		if serr != nil || !fi.IsDir() {
			continue
		}
		if os.RemoveAll(m) == nil {
			removed++
		}
	}
	return removed, nil
}

func installFomodFrom(a archive, modName, modsDir string, selectedIDs []string, prog ProgressFunc) (string, error) {
	prog.emit(Progress{Phase: "plan", Message: "Reading FOMOD config…"})
	cfgEntry := findFomodConfig(a.names())
	if cfgEntry == "" {
		return "", fmt.Errorf("not a FOMOD archive")
	}
	rc, err := a.open(cfgEntry)
	if err != nil {
		return "", err
	}
	cfg, err := parseFomod(rc)
	rc.Close()
	if err != nil {
		return "", err
	}
	root := fomodRoot(cfgEntry)

	prog.emit(Progress{Phase: "plan", Message: "Resolving selected options…"})
	plan := buildPlan(cfg, selectedIDs)

	modDir := uniqueDir(modsDir, modName)
	if err := os.MkdirAll(modDir, 0o755); err != nil {
		return "", err
	}

	// Resolve every instruction to concrete (archiveEntry -> destRel) pairs,
	// honoring priority then document order; last writer wins per destination.
	resolved := map[string]string{} // destRel(lower) -> archive entry
	destCase := map[string]string{} // destRel(lower) -> destRel (cased)
	for _, ins := range plan {
		expandInstr(a, root, ins, resolved, destCase)
	}

	if len(resolved) == 0 {
		os.RemoveAll(modDir)
		return "", fmt.Errorf("nothing was selected to install")
	}

	// Extract in ARCHIVE order so a solid .7z decompresses sequentially (O(n)).
	// Pairing each selected archive entry with its destination(s), then walking
	// the archive's own file order, avoids the O(n²) re-seek that makes big
	// solid mods (SMIM) take 10+ minutes instead of seconds.
	type item struct {
		entry string
		dest  string
		pos   int
	}
	pos := make(map[string]int, len(resolved))
	for i, n := range a.names() {
		pos[strings.ToLower(n)] = i
	}
	items := make([]item, 0, len(resolved))
	for destLower, entry := range resolved {
		items = append(items, item{entry: entry, dest: destCase[destLower], pos: pos[strings.ToLower(entry)]})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].pos < items[j].pos })

	total := len(items)
	for i, it := range items {
		dst, err := safeJoin(modDir, it.dest)
		if err != nil {
			continue
		}
		prog.emit(Progress{Phase: "extract", Message: it.dest, Current: i + 1, Total: total})
		if err := writeEntry(a, it.entry, dst); err != nil {
			os.RemoveAll(modDir)
			return "", err
		}
	}
	return modDir, nil
}

// buildPlan computes the ordered instruction list from the selection.
func buildPlan(cfg *FomodConfig, selectedIDs []string) []fileInstr {
	selected := map[string]bool{}
	for _, id := range selectedIDs {
		selected[id] = true
	}

	// Flags set by selected plugins (later selections override).
	flags := map[string]string{}
	var plan []fileInstr
	plan = append(plan, cfg.required...)

	for _, step := range cfg.Steps {
		for _, group := range step.Groups {
			for _, p := range group.Plugins {
				if !selected[p.ID] {
					continue
				}
				plan = append(plan, p.files...)
				for _, f := range p.flags {
					flags[f.name] = f.value
				}
			}
		}
	}

	for _, c := range cfg.conditions {
		if depsSatisfied(c.deps, flags) {
			plan = append(plan, c.files...)
		}
	}

	// Stable sort by priority (ascending). Stable keeps document order on ties.
	sort.SliceStable(plan, func(i, j int) bool { return plan[i].priority < plan[j].priority })
	return plan
}

func depsSatisfied(d depGroup, flags map[string]string) bool {
	if len(d.flags) == 0 {
		return true
	}
	if strings.EqualFold(d.operator, "Or") {
		for _, fd := range d.flags {
			if flags[fd.flag] == fd.value {
				return true
			}
		}
		return false
	}
	for _, fd := range d.flags { // And
		if flags[fd.flag] != fd.value {
			return false
		}
	}
	return true
}

// expandInstr turns one file/folder instruction into dest->entry mappings.
func expandInstr(a archive, root string, ins fileInstr, resolved, destCase map[string]string) {
	if ins.isFolder {
		srcPrefix := joinArchive(root, ins.source) + "/"
		lowPrefix := strings.ToLower(srcPrefix)
		for _, entry := range a.names() {
			le := strings.ToLower(norm(entry))
			if !strings.HasPrefix(le, lowPrefix) {
				continue
			}
			suffix := norm(entry)[len(srcPrefix):]
			if suffix == "" {
				continue
			}
			destRel := suffix
			if ins.dest != "" {
				destRel = cleanRel(ins.dest + "/" + suffix)
			}
			put(resolved, destCase, destRel, entry)
		}
		return
	}
	// single file
	entry := joinArchive(root, ins.source)
	destRel := ins.source
	if ins.dest != "" {
		destRel = ins.dest
	}
	put(resolved, destCase, cleanRel(destRel), entry)
}

func put(resolved, destCase map[string]string, destRel, entry string) {
	destRel = norm(destRel)
	low := strings.ToLower(destRel)
	resolved[low] = entry
	destCase[low] = destRel
}

func joinArchive(root, source string) string {
	source = norm(source)
	if root == "" {
		return path.Clean(source)
	}
	return path.Clean(norm(root) + source)
}
