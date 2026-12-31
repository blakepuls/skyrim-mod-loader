// Package pack reads and writes .smlpack files: a single, self-contained modpack
// archive that bundles a manifest (profile + per-mod provenance + load order)
// together with every mod's files. A .smlpack is a ZIP (stored, not deflated —
// game assets are already compressed, so this keeps export fast) laid out as:
//
//	manifest.json
//	mods/<modId>/<files…>
//
// The whole point: drop one file on a server, pull it back later, and rebuild the
// exact load order offline — no Nexus required. The Nexus provenance carried in
// the manifest is only so individual mods can be updated after import.
package pack

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"skyrim-mod-loader/internal/modmeta"
)

// SchemaVersion is the manifest format version.
//
//	1 — mods + plugin load order only.
//	2 — adds game-root mods (ENB/ReShade/preloaders) and the pack background image,
//	    so a .smlpack is truly self-contained.
//	3 — adds the pack's tuned INIs and its overwrite folder (DynDOLOD/PGPatcher
//	    output), so import lands a complete, ready-to-play MO2 instance.
const SchemaVersion = 3

const manifestName = "manifest.json"
const modsPrefix = "mods/"
const rootPrefix = "root/"
const bgPrefix = "background/"
const iniPrefix = "ini/"
const overwritePrefix = "overwrite/"

// Extras are the per-pack side directories bundled alongside mods. On export
// these are sources to read; on import they are targets to write. Either field
// may be "" to skip that section (older packs simply have no such entries).
type Extras struct {
	IniDir       string // the pack's Skyrim.ini / SkyrimPrefs.ini
	OverwriteDir string // the pack's captured tool/game writes
}

// Manifest is the pack's table of contents.
type Manifest struct {
	Schema     int         `json:"schema"`
	Name       string      `json:"name"`
	CreatedAt  time.Time   `json:"createdAt"`
	GameDomain string      `json:"gameDomain"`
	Mods       []ModEntry  `json:"mods"`                 // in priority order (index 0 = highest)
	Plugins    []string    `json:"plugins"`              // plugin load order
	RootMods   []RootEntry `json:"rootMods,omitempty"`   // game-root mods, priority order
	Background string      `json:"background,omitempty"` // basename of the bundled background image
}

// ModEntry is one mod's place in the pack: its id, whether it was enabled, and
// its full provenance record (for post-import update checks).
type ModEntry struct {
	ID      string       `json:"id"`
	Enabled bool         `json:"enabled"`
	Meta    modmeta.Meta `json:"meta"`
}

// RootEntry is one game-root mod's place in the pack. Its files are bundled under
// root/<id>/ in the archive; only the id + enabled state live in the manifest.
type RootEntry struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
}

// Progress reports export/import status.
type Progress struct {
	Phase   string // "scan" | "write" | "extract" | "done"
	Message string
	Current int
	Total   int
}

// ProgressFunc receives Progress updates (nil is fine).
type ProgressFunc func(Progress)

func (f ProgressFunc) emit(p Progress) {
	if f != nil {
		f(p)
	}
}

// Export writes a .smlpack to dest containing the manifest, every listed mod's
// files (from <modsDir>/<id>), every listed game-root mod's files (from
// <modsDir>/.root/<id>), and the background image at bgPath (if any). Missing mod or
// root folders are skipped (their manifest entry is dropped) so a stale profile entry
// can't abort the export. bgPath may be "" for no background.
func Export(dest string, m Manifest, modsDir, bgPath string, extras Extras, prog ProgressFunc) error {
	m.Schema = SchemaVersion
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now()
	}
	rootDir := filepath.Join(modsDir, ".root")

	// Keep only mods/root-mods whose folders actually exist, and count files for
	// progress. Each planned file knows its archive name and on-disk source.
	prog.emit(Progress{Phase: "scan", Message: "Scanning mods…"})
	type plannedFile struct {
		arcName string // path inside the zip
		srcPath string // absolute source on disk
		label   string // progress message
	}
	var plan []plannedFile

	keptMods := make([]ModEntry, 0, len(m.Mods))
	for _, e := range m.Mods {
		dir := filepath.Join(modsDir, e.ID)
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			continue
		}
		for _, rel := range listRel(dir) {
			plan = append(plan, plannedFile{
				arcName: modsPrefix + e.ID + "/" + rel,
				srcPath: filepath.Join(dir, filepath.FromSlash(rel)),
				label:   e.ID + "/" + rel,
			})
		}
		keptMods = append(keptMods, e)
	}
	m.Mods = keptMods

	keptRoot := make([]RootEntry, 0, len(m.RootMods))
	for _, e := range m.RootMods {
		dir := filepath.Join(rootDir, e.ID)
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			continue
		}
		for _, rel := range listRel(dir) {
			plan = append(plan, plannedFile{
				arcName: rootPrefix + e.ID + "/" + rel,
				srcPath: filepath.Join(dir, filepath.FromSlash(rel)),
				label:   ".root/" + e.ID + "/" + rel,
			})
		}
		keptRoot = append(keptRoot, e)
	}
	m.RootMods = keptRoot

	// Background image (optional). Drop the manifest reference if its file is gone.
	if bgPath != "" && m.Background != "" {
		if info, err := os.Stat(bgPath); err == nil && !info.IsDir() {
			plan = append(plan, plannedFile{
				arcName: bgPrefix + m.Background,
				srcPath: bgPath,
				label:   "background/" + m.Background,
			})
		} else {
			m.Background = ""
		}
	} else {
		m.Background = ""
	}

	// The pack's tuned INIs (Skyrim.ini / SkyrimPrefs.ini) and its overwrite
	// folder (DynDOLOD/PGPatcher output, captured game writes) — so the imported
	// instance is complete and playable, not just a mod list.
	// The INI dir is the pack's MO2 profile dir, which also holds
	// modlist.txt/plugins.txt/sml.json — bundle only the actual .ini files; the
	// profile itself is carried in the manifest.
	for _, rel := range listRel(extras.IniDir) {
		if !strings.EqualFold(filepath.Ext(rel), ".ini") {
			continue
		}
		plan = append(plan, plannedFile{
			arcName: iniPrefix + rel,
			srcPath: filepath.Join(extras.IniDir, filepath.FromSlash(rel)),
			label:   "ini/" + rel,
		})
	}
	for _, rel := range listRel(extras.OverwriteDir) {
		plan = append(plan, plannedFile{
			arcName: overwritePrefix + rel,
			srcPath: filepath.Join(extras.OverwriteDir, filepath.FromSlash(rel)),
			label:   "overwrite/" + rel,
		})
	}

	total := len(plan)

	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)

	// Manifest first so a reader can stream it without scanning the whole file.
	if err := writeManifest(zw, m); err != nil {
		zw.Close()
		f.Close()
		os.Remove(dest)
		return err
	}

	written := 0
	for _, pf := range plan {
		written++
		prog.emit(Progress{Phase: "write", Message: pf.label, Current: written, Total: total})
		if err := addFile(zw, pf.arcName, pf.srcPath); err != nil {
			zw.Close()
			f.Close()
			os.Remove(dest)
			return fmt.Errorf("add %s: %w", pf.label, err)
		}
	}

	if err := zw.Close(); err != nil {
		f.Close()
		os.Remove(dest)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(dest)
		return err
	}
	prog.emit(Progress{Phase: "done", Message: "Exported", Current: total, Total: total})
	return nil
}

// ReadManifest opens a .smlpack and decodes just its manifest (no extraction).
func ReadManifest(src string) (Manifest, error) {
	zr, err := zip.OpenReader(src)
	if err != nil {
		return Manifest{}, err
	}
	defer zr.Close()
	for _, zf := range zr.File {
		if zf.Name == manifestName {
			rc, err := zf.Open()
			if err != nil {
				return Manifest{}, err
			}
			defer rc.Close()
			var m Manifest
			if err := json.NewDecoder(rc).Decode(&m); err != nil {
				return Manifest{}, err
			}
			return m, nil
		}
	}
	return Manifest{}, fmt.Errorf("%s is not a valid .smlpack (no manifest)", filepath.Base(src))
}

// Extract unpacks a .smlpack: mods into modsDir/<id>, game-root mods into
// modsDir/.root/<id> (each replacing any existing folder of the same id), and the
// background image into bgDir. It returns the manifest plus the mod ids written.
// bgDir may be "" to skip restoring the background. v1 packs (no root/background
// sections) extract cleanly — those entries simply aren't present.
func Extract(src, modsDir, bgDir string, extras Extras, prog ProgressFunc) (Manifest, []string, error) {
	zr, err := zip.OpenReader(src)
	if err != nil {
		return Manifest{}, nil, err
	}
	defer zr.Close()

	rootDir := filepath.Join(modsDir, ".root")

	var manifest Manifest
	var fileEntries []*zip.File
	for _, zf := range zr.File {
		if zf.Name == manifestName {
			rc, err := zf.Open()
			if err != nil {
				return Manifest{}, nil, err
			}
			err = json.NewDecoder(rc).Decode(&manifest)
			rc.Close()
			if err != nil {
				return Manifest{}, nil, err
			}
			continue
		}
		if strings.HasSuffix(zf.Name, "/") {
			continue
		}
		if strings.HasPrefix(zf.Name, modsPrefix) ||
			strings.HasPrefix(zf.Name, rootPrefix) ||
			strings.HasPrefix(zf.Name, bgPrefix) ||
			strings.HasPrefix(zf.Name, iniPrefix) ||
			strings.HasPrefix(zf.Name, overwritePrefix) {
			fileEntries = append(fileEntries, zf)
		}
	}
	if manifest.Schema == 0 {
		return Manifest{}, nil, fmt.Errorf("%s is not a valid .smlpack (no manifest)", filepath.Base(src))
	}

	// Clear out mod/root folders we're about to replace so stale files don't linger.
	idSet := map[string]bool{}
	for _, e := range manifest.Mods {
		idSet[e.ID] = true
	}
	for id := range idSet {
		_ = os.RemoveAll(filepath.Join(modsDir, id))
	}
	for _, e := range manifest.RootMods {
		_ = os.RemoveAll(filepath.Join(rootDir, e.ID))
	}

	total := len(fileEntries)
	for i, zf := range fileEntries {
		var base, rel string
		switch {
		case strings.HasPrefix(zf.Name, modsPrefix):
			base, rel = modsDir, strings.TrimPrefix(zf.Name, modsPrefix)
		case strings.HasPrefix(zf.Name, rootPrefix):
			base, rel = rootDir, strings.TrimPrefix(zf.Name, rootPrefix)
		case strings.HasPrefix(zf.Name, bgPrefix):
			if bgDir == "" {
				continue
			}
			base, rel = bgDir, strings.TrimPrefix(zf.Name, bgPrefix)
		case strings.HasPrefix(zf.Name, iniPrefix):
			if extras.IniDir == "" {
				continue
			}
			base, rel = extras.IniDir, strings.TrimPrefix(zf.Name, iniPrefix)
		case strings.HasPrefix(zf.Name, overwritePrefix):
			if extras.OverwriteDir == "" {
				continue
			}
			base, rel = extras.OverwriteDir, strings.TrimPrefix(zf.Name, overwritePrefix)
		}
		dst, err := safeJoin(base, rel)
		if err != nil {
			continue
		}
		prog.emit(Progress{Phase: "extract", Message: rel, Current: i + 1, Total: total})
		if err := extractFile(zf, dst); err != nil {
			return Manifest{}, nil, fmt.Errorf("extract %s: %w", rel, err)
		}
	}

	ids := make([]string, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}
	prog.emit(Progress{Phase: "done", Message: "Imported", Current: total, Total: total})
	return manifest, ids, nil
}

// --- helpers ---

func writeManifest(zw *zip.Writer, m Manifest) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	w, err := zw.CreateHeader(&zip.FileHeader{Name: manifestName, Method: zip.Deflate})
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

// addFile stores a file with no compression (game assets don't compress well and
// Store keeps multi-GB exports fast).
func addFile(zw *zip.Writer, name, srcPath string) error {
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()
	w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
	if err != nil {
		return err
	}
	_, err = io.Copy(w, in)
	return err
}

func extractFile(zf *zip.File, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	rc, err := zf.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, rc)
	return err
}

// listRel returns all files under root as slash-separated relative paths.
func listRel(root string) []string {
	var out []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	return out
}

// safeJoin joins base and a slash-relative path, rejecting traversal outside base.
func safeJoin(base, rel string) (string, error) {
	clean := path.Clean("/" + rel)
	full := filepath.Join(base, filepath.FromSlash(strings.TrimPrefix(clean, "/")))
	rl, err := filepath.Rel(base, full)
	if err != nil || rl == ".." || strings.HasPrefix(rl, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("unsafe path %q", rel)
	}
	return full, nil
}
