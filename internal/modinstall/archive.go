// Package modinstall installs mods from downloaded archives — both "simple"
// archives whose contents already mirror the Data layout, and FOMOD archives
// that ship a fomod/ installer config with selectable options.
package modinstall

import (
	"archive/zip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/bodgit/sevenzip"
)

// archive is a uniform read interface over a .zip or .7z file. Entry names are
// normalized to forward slashes.
type archive interface {
	names() []string
	open(name string) (io.ReadCloser, error)
	io.Closer
}

// openArchive opens a .zip, a .7z, or a directory — all presented through the
// same interface, so FOMOD detection / install works whether the user dropped
// an archive or an already-extracted folder.
func openArchive(p string) (archive, error) {
	if info, err := os.Stat(p); err == nil && info.IsDir() {
		return openDir(p)
	}
	switch strings.ToLower(filepath.Ext(p)) {
	case ".zip":
		return openZip(p)
	case ".7z":
		return openSeven(p)
	case ".rar":
		// RAR has no pure-Go decoder wired up here; it is handled exclusively by
		// the native 7-Zip path (which never reaches openArchive). If we land
		// here, 7z.exe was missing or failed.
		return nil, fmt.Errorf(".rar archives require 7-Zip — install it from https://www.7-zip.org and try again")
	default:
		return nil, fmt.Errorf("unsupported archive type %q (.zip, .7z, and .rar are supported)", filepath.Ext(p))
	}
}

// IsSupportedArchive reports whether a path looks like an installable archive.
// .rar is only supported when system 7-Zip is available, since it's the only
// decoder here that can read RAR.
func IsSupportedArchive(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".zip", ".7z":
		return true
	case ".rar":
		return sevenZipPath() != ""
	}
	return false
}

// ArchiveNames lists the entry names inside an archive or folder (forward-slash
// relative paths), without extracting. Used to classify a drop (e.g. root-shaped
// vs Data-layout) before committing to an install location.
func ArchiveNames(p string) ([]string, error) {
	if sevenZipPath() != "" && isArchiveFile(p) {
		if names, err := sevenList(p); err == nil {
			return names, nil
		}
	}
	a, err := openArchive(p)
	if err != nil {
		return nil, err
	}
	defer a.Close()
	return a.names(), nil
}

// ReadArchiveFile extracts a single entry from an archive (or folder) into
// memory without unpacking the whole thing — used to pull FOMOD preview images
// on demand. Native 7z (case-insensitive single-file extract) is tried first,
// falling back to the pure-Go reader.
func ReadArchiveFile(archivePath, entry string) ([]byte, error) {
	if sevenZipPath() != "" && isArchiveFile(archivePath) {
		if data, err := sevenCat(archivePath, entry); err == nil {
			return data, nil
		}
	}
	a, err := openArchive(archivePath)
	if err != nil {
		return nil, err
	}
	defer a.Close()
	rc, err := a.open(entry)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// ReadArchiveFiles extracts several entries in one pass and returns their
// contents keyed by the requested entry name. Missing or unreadable entries are
// omitted rather than failing the whole batch (a stale FOMOD image reference
// shouldn't sink every preview). Native 7z decompresses a solid block once for
// the entire set; the pure-Go fallback (only when 7z is absent) reads each entry
// individually. Used to load all of a FOMOD's preview images at once.
func ReadArchiveFiles(archivePath string, entries []string) (map[string][]byte, error) {
	if len(entries) == 0 {
		return map[string][]byte{}, nil
	}
	if sevenZipPath() != "" && isArchiveFile(archivePath) {
		if out, err := sevenExtractFilesToMem(archivePath, entries); err == nil {
			return out, nil
		}
	}
	a, err := openArchive(archivePath)
	if err != nil {
		return nil, err
	}
	defer a.Close()
	out := make(map[string][]byte, len(entries))
	for _, e := range entries {
		rc, oerr := a.open(e)
		if oerr != nil {
			continue
		}
		data, rerr := io.ReadAll(rc)
		rc.Close()
		if rerr == nil {
			out[e] = data
		}
	}
	return out, nil
}

func norm(name string) string { return strings.ReplaceAll(name, `\`, "/") }

// ── zip ──────────────────────────────────────────────────────────────────────

type zipArchive struct {
	r       *zip.ReadCloser
	byLower map[string]*zip.File
	all     []string
}

func openZip(p string) (*zipArchive, error) {
	r, err := zip.OpenReader(p)
	if err != nil {
		return nil, err
	}
	z := &zipArchive{r: r, byLower: map[string]*zip.File{}}
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		n := norm(f.Name)
		z.all = append(z.all, n)
		z.byLower[strings.ToLower(n)] = f
	}
	return z, nil
}

func (z *zipArchive) names() []string { return z.all }
func (z *zipArchive) open(name string) (io.ReadCloser, error) {
	f, ok := z.byLower[strings.ToLower(norm(name))]
	if !ok {
		return nil, fmt.Errorf("entry not found: %s", name)
	}
	return f.Open()
}
func (z *zipArchive) Close() error { return z.r.Close() }

// ── 7z ───────────────────────────────────────────────────────────────────────

type sevenArchive struct {
	r       *sevenzip.ReadCloser
	byLower map[string]*sevenzip.File
	all     []string
}

func openSeven(p string) (*sevenArchive, error) {
	r, err := sevenzip.OpenReader(p)
	if err != nil {
		return nil, err
	}
	s := &sevenArchive{r: r, byLower: map[string]*sevenzip.File{}}
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		n := norm(f.Name)
		s.all = append(s.all, n)
		s.byLower[strings.ToLower(n)] = f
	}
	return s, nil
}

func (s *sevenArchive) names() []string { return s.all }
func (s *sevenArchive) open(name string) (io.ReadCloser, error) {
	f, ok := s.byLower[strings.ToLower(norm(name))]
	if !ok {
		return nil, fmt.Errorf("entry not found: %s", name)
	}
	return f.Open()
}
func (s *sevenArchive) Close() error { return s.r.Close() }

// ── directory (already-extracted mod / FOMOD) ────────────────────────────────

type dirArchive struct {
	root    string
	all     []string          // forward-slash relative paths
	byLower map[string]string // lower rel -> actual rel
}

func openDir(root string) (*dirArchive, error) {
	d := &dirArchive{root: root, byLower: map[string]string{}}
	err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		n := norm(rel)
		d.all = append(d.all, n)
		d.byLower[strings.ToLower(n)] = n
		return nil
	})
	if err != nil {
		return nil, err
	}
	return d, nil
}

func (d *dirArchive) names() []string { return d.all }
func (d *dirArchive) open(name string) (io.ReadCloser, error) {
	rel, ok := d.byLower[strings.ToLower(norm(name))]
	if !ok {
		return nil, fmt.Errorf("entry not found: %s", name)
	}
	return os.Open(filepath.Join(d.root, filepath.FromSlash(rel)))
}
func (d *dirArchive) Close() error { return nil }

// ── helpers ──────────────────────────────────────────────────────────────────

// dataRootDirs are the canonical top-level folders of the game's Data layout.
// When an archive's single shared top folder is one of these, it is real mod
// content, not a vanity wrapper — stripping it (e.g. turning SKSE\Plugins\x.dll
// into Plugins\x.dll) would put files where the game never looks. A texture-only
// or SKSE-plugin-only mod whose archive contains just one such folder must keep
// it.
var dataRootDirs = map[string]bool{
	"skse": true, "sksevr": true, "meshes": true, "textures": true,
	"scripts": true, "interface": true, "sound": true, "music": true,
	"video": true, "strings": true, "dialogueviews": true, "grass": true,
	"lodsettings": true, "materials": true, "shadersfx": true, "source": true,
	"seq": true, "facegen": true, "actors": true, "fonts": true,
	"netscriptframework": true, "dllplugins": true, "calientetools": true,
	"dyndolod": true, "mcm": true, "skyproc patchers": true, "tools": true,
	"distantlod": true, "planetdata": true, "bashtags": true,
}

// rootPrefix returns the single top-level folder shared by every entry, or ""
// if entries live at the archive root or that folder is a real Data directory.
// Many mods wrap everything in one vanity folder (e.g. "SkyUI/…"); that wrapper
// is stripped, but a genuine Data folder (SKSE, textures, meshes, …) is kept.
func rootPrefix(names []string) string {
	prefix := ""
	for i, n := range names {
		top := ""
		if idx := strings.IndexByte(n, '/'); idx >= 0 {
			top = n[:idx+1]
		} else {
			return "" // a file at the root → no common wrapper
		}
		if i == 0 {
			prefix = top
		} else if !strings.EqualFold(prefix, top) {
			return ""
		}
	}
	if dataRootDirs[strings.ToLower(strings.TrimRight(prefix, "/"))] {
		return "" // real Data folder, not a wrapper — don't strip it
	}
	return prefix
}

// writeEntry extracts one archive entry to dst (creating parent dirs).
func writeEntry(a archive, entryName, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	rc, err := a.open(entryName)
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

// safeJoin joins root and rel, rejecting path traversal.
func safeJoin(root, rel string) (string, error) {
	rel = filepath.FromSlash(rel)
	dst := filepath.Join(root, rel)
	if rel == "" || strings.Contains(rel, "..") {
		return "", fmt.Errorf("unsafe path: %s", rel)
	}
	return dst, nil
}

// uniqueDir returns base, or base (2), base (3)… if it already exists, so a
// second install of the same archive doesn't clobber an existing mod.
func uniqueDir(parent, base string) string {
	candidate := filepath.Join(parent, base)
	for i := 2; ; i++ {
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
		candidate = filepath.Join(parent, fmt.Sprintf("%s (%d)", base, i))
	}
}

// archiveModName derives a mod folder name from the archive filename.
func archiveModName(archivePath string) string {
	base := filepath.Base(archivePath)
	base = strings.TrimSuffix(base, filepath.Ext(base))
	base = sanitize(base)
	if base == "" {
		base = "Mod"
	}
	return base
}

func sanitize(s string) string {
	s = strings.TrimSpace(s)
	repl := func(r rune) rune {
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			return '_'
		}
		return r
	}
	return strings.Map(repl, s)
}

// cleanRel cleans a forward-slash relative path.
func cleanRel(p string) string {
	return path.Clean(norm(p))
}
