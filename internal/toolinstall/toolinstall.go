// Package toolinstall downloads and installs external Skyrim modding tools
// (LOOT, xEdit, DynDOLOD, BodySlide, FNIS) the same way the skse/enb packages
// install the script extender and ENBSeries: one click, no website visit.
//
// Tools come from two kinds of source:
//   - GitHub releases (LOOT, xEdit, PGPatcher, Pandora) — a public releases API,
//     always downloadable.
//   - Nexus Mods (DynDOLOD, BodySlide, FNIS) — only Premium accounts can fetch a
//     direct link via the API, so the app layer falls back to opening the mod
//     page when that isn't available. This package stays source-agnostic: it
//     resolves GitHub URLs itself and otherwise just downloads + extracts a URL
//     the caller resolved (e.g. via the Nexus client).
package toolinstall

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bodgit/sevenzip"
)

const userAgent = "SkyrimModLoader/1.0 (+https://github.com/)"

// Source identifies where a tool is downloaded from.
type Source string

const (
	SourceGitHub Source = "github"
	SourceNexus  Source = "nexus"
)

// Catalog describes one auto-installable tool.
type Catalog struct {
	Kind     string   // stable kind id (matches tools.KnownTools where applicable)
	Name     string   // display name
	Source   Source   // github | nexus
	UseVfs   bool     // register with VFS launch on by default
	ExeNames []string // executable(s) to locate after extraction / to launch

	// GitHub source
	Repo      string // "owner/name"
	AssetHint string // substring that selects the right release asset (case-insensitive)

	// Nexus source
	Domain  string // game domain, e.g. "skyrimspecialedition"
	ModID   int    // Nexus mod id
	PageURL string // mod page, used for the "open on Nexus" fallback
}

// Tools is the catalog of auto-installable modding tools. Mod ids / repos
// verified against the live sources.
var Tools = []Catalog{
	{
		Kind: "loot", Name: "LOOT", Source: SourceGitHub, UseVfs: true,
		Repo: "loot/loot", AssetHint: "win64.7z",
		ExeNames: []string{"LOOT.exe"},
	},
	{
		Kind: "xedit", Name: "SSEEdit (xEdit)", Source: SourceGitHub, UseVfs: true,
		Repo: "TES5Edit/TES5Edit", AssetHint: ".7z",
		// Newer unified xEdit ships per-game binaries (xTESEdit* for TES games)
		// instead of the old game-named copies (SSEEdit*). List 64-bit first so
		// FindExe prefers it. See internal/tools.KnownTools for the launch args.
		ExeNames: []string{"xTESEdit64.exe", "SSEEdit64.exe", "xEdit64.exe", "xTESEdit.exe", "SSEEdit.exe", "xEdit.exe"},
	},
	{
		Kind: "pgpatcher", Name: "PGPatcher (ParallaxGen)", Source: SourceGitHub, UseVfs: true,
		Repo: "hakasapl/PGPatcher", AssetHint: ".zip",
		PageURL:  "https://www.nexusmods.com/skyrimspecialedition/mods/120946",
		ExeNames: []string{"PGPatcher.exe", "ParallaxGen.exe"},
	},
	{
		Kind: "dyndolod", Name: "DynDOLOD 3", Source: SourceNexus, UseVfs: true,
		Domain: "skyrimspecialedition", ModID: 68518,
		PageURL:  "https://www.nexusmods.com/skyrimspecialedition/mods/68518",
		ExeNames: []string{"DynDOLODx64.exe", "DynDOLOD.exe"},
	},
	{
		Kind: "bodyslide", Name: "BodySlide and Outfit Studio", Source: SourceNexus, UseVfs: true,
		Domain: "skyrimspecialedition", ModID: 201,
		PageURL:  "https://www.nexusmods.com/skyrimspecialedition/mods/201",
		ExeNames: []string{"BodySlide x64.exe", "BodySlide.exe"},
	},
	{
		Kind: "fnis", Name: "FNIS", Source: SourceNexus, UseVfs: true,
		Domain: "skyrimspecialedition", ModID: 3038,
		PageURL:  "https://www.nexusmods.com/skyrimspecialedition/mods/3038",
		ExeNames: []string{"GenerateFNISforUsers.exe"},
	},
	{
		// Modern FNIS/Nemesis replacement. GitHub releases ship a self-contained
		// win-x64 .NET build ("win-x64_net") that bundles the runtime, so the
		// one-click install works without a separate .NET install; the plain
		// framework-dependent .zip would need .NET 8 present.
		Kind: "pandora", Name: "Pandora Behaviour Engine+", Source: SourceGitHub, UseVfs: true,
		Repo: "Monitor221hz/Pandora-Behaviour-Engine-Plus", AssetHint: "win-x64",
		PageURL:  "https://www.nexusmods.com/skyrimspecialedition/mods/133232",
		ExeNames: []string{"Pandora Behaviour Engine+.exe", "Pandora Behaviour Engine.exe"},
	},
}

// ByKind returns the catalog entry for a kind.
func ByKind(kind string) (Catalog, bool) {
	for _, c := range Tools {
		if c.Kind == kind {
			return c, true
		}
	}
	return Catalog{}, false
}

// --- GitHub release resolution ---

type ghRelease struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

// ResolveGitHub returns the download URL and version (tag) of the best release
// asset for a repo. It prefers an asset whose name contains hint (e.g.
// "win64.7z"), then any .7z, then any .zip.
func ResolveGitHub(repo, hint string) (url, version string, err error) {
	body, err := httpGet(fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", repo), 20*time.Second)
	if err != nil {
		return "", "", err
	}
	defer body.Close()
	var rel ghRelease
	if err := json.NewDecoder(io.LimitReader(body, 1<<20)).Decode(&rel); err != nil {
		return "", "", fmt.Errorf("parse GitHub release for %s: %w", repo, err)
	}

	hint = strings.ToLower(hint)
	var byHint, by7z, byZip string
	for _, a := range rel.Assets {
		n := strings.ToLower(a.Name)
		if hint != "" && strings.Contains(n, hint) && byHint == "" {
			byHint = a.URL
		}
		if strings.HasSuffix(n, ".7z") && by7z == "" {
			by7z = a.URL
		}
		if strings.HasSuffix(n, ".zip") && byZip == "" {
			byZip = a.URL
		}
	}
	switch {
	case byHint != "":
		url = byHint
	case by7z != "":
		url = by7z
	case byZip != "":
		url = byZip
	default:
		return "", "", fmt.Errorf("no downloadable archive (.7z/.zip) in the latest %s release — install it manually", repo)
	}
	return url, strings.TrimPrefix(rel.TagName, "v"), nil
}

// --- Download + extract ---

// DownloadExtract downloads url to a temp file, extracts it into destDir
// (replacing any existing contents), and returns nil. The archive type is
// inferred from the URL — use DownloadExtractAs when the URL has no clean
// extension (e.g. a Nexus CDN link with query parameters).
func DownloadExtract(url, destDir string) error {
	return DownloadExtractAs(url, url, destDir)
}

// DownloadExtractAs is DownloadExtract with an explicit name hint used to
// determine the archive type (.7z / .zip). A single common wrapper folder inside
// the archive is stripped so the tool's files land directly in destDir.
func DownloadExtractAs(url, nameHint, destDir string) error {
	tmp, err := os.CreateTemp("", "smltool-*"+archiveExt(nameHint))
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	body, err := httpGet(url, 10*time.Minute)
	if err != nil {
		tmp.Close()
		return err
	}
	_, copyErr := io.Copy(tmp, body)
	body.Close()
	tmp.Close()
	if copyErr != nil {
		return fmt.Errorf("download %s: %w", url, copyErr)
	}

	if err := os.RemoveAll(destDir); err != nil {
		return fmt.Errorf("clear %s: %w", destDir, err)
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	return ExtractArchive(tmpPath, destDir)
}

// ExtractArchive extracts a .7z or .zip into destDir, stripping a single
// top-level wrapper folder when the whole archive is nested under one.
func ExtractArchive(archivePath, destDir string) error {
	switch strings.ToLower(filepath.Ext(archivePath)) {
	case ".7z":
		return extract7z(archivePath, destDir)
	case ".zip":
		return extractZip(archivePath, destDir)
	default:
		return fmt.Errorf("unsupported archive type: %s", filepath.Ext(archivePath))
	}
}

func extract7z(archivePath, destDir string) error {
	r, err := sevenzip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open archive: %w", err)
	}
	defer r.Close()
	names := make([]string, 0, len(r.File))
	for _, f := range r.File {
		if !f.FileInfo().IsDir() {
			names = append(names, f.Name)
		}
	}
	prefix := commonPrefix(names)
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		dest, ok := routeEntry(f.Name, prefix, destDir)
		if !ok {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("read %s: %w", f.Name, err)
		}
		err = writeFile(rc, dest)
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func extractZip(archivePath, destDir string) error {
	r, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open archive: %w", err)
	}
	defer r.Close()
	names := make([]string, 0, len(r.File))
	for _, f := range r.File {
		if !f.FileInfo().IsDir() {
			names = append(names, f.Name)
		}
	}
	prefix := commonPrefix(names)
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		dest, ok := routeEntry(f.Name, prefix, destDir)
		if !ok {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("read %s: %w", f.Name, err)
		}
		err = writeFile(rc, dest)
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// routeEntry strips the wrapper prefix and returns the safe destination path for
// an archive entry, guarding against path traversal. ok=false means skip.
func routeEntry(name, prefix, destDir string) (string, bool) {
	rel := name
	if prefix != "" {
		if !strings.HasPrefix(rel, prefix) {
			return "", false
		}
		rel = strings.TrimPrefix(rel, prefix)
	}
	rel = filepath.FromSlash(rel)
	if rel == "" || strings.Contains(rel, "..") {
		return "", false
	}
	return filepath.Join(destDir, rel), true
}

func writeFile(rc io.Reader, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dest)
	if err != nil {
		return fmt.Errorf("write %s: %w", dest, err)
	}
	defer out.Close()
	if _, err := io.Copy(out, rc); err != nil {
		return fmt.Errorf("extract to %s: %w", dest, err)
	}
	return nil
}

// commonPrefix returns the single top-level folder shared by every entry (with
// trailing slash), or "" when files live at multiple roots. Archive names use
// forward slashes.
func commonPrefix(names []string) string {
	first := ""
	for _, n := range names {
		n = strings.ReplaceAll(n, `\`, "/")
		slash := strings.IndexByte(n, '/')
		if slash < 0 {
			return "" // a file at the archive root → no single wrapper
		}
		top := n[:slash+1]
		if first == "" {
			first = top
		} else if first != top {
			return ""
		}
	}
	return first
}

// FindExe locates the first matching executable anywhere under root. Names are
// matched case-insensitively; the catalog order of names is the priority.
func FindExe(root string, exeNames []string) (string, error) {
	want := map[string]int{}
	for i, n := range exeNames {
		want[strings.ToLower(n)] = i
	}
	bestPath := ""
	bestRank := len(exeNames)
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		if rank, ok := want[strings.ToLower(info.Name())]; ok && rank < bestRank {
			bestRank = rank
			bestPath = path
		}
		return nil
	})
	if bestPath == "" {
		return "", fmt.Errorf("none of %v found after extraction", exeNames)
	}
	return bestPath, nil
}

func archiveExt(nameHint string) string {
	// Drop any query string / fragment so a CDN URL like ".../FNIS.7z?md5=…"
	// still classifies as a .7z.
	if i := strings.IndexAny(nameHint, "?#"); i >= 0 {
		nameHint = nameHint[:i]
	}
	ext := strings.ToLower(filepath.Ext(nameHint))
	if ext == ".zip" {
		return ext
	}
	return ".7z"
}

func httpGet(url string, timeout time.Duration) (io.ReadCloser, error) {
	client := &http.Client{Timeout: timeout}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GET %s: HTTP %d", url, resp.StatusCode)
	}
	return resp.Body, nil
}
