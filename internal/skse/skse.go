// Package skse handles detecting, downloading, and installing the Skyrim
// Script Extender (SKSE64) into the game folder so the user never has to visit
// the SKSE website or extract anything by hand.
package skse

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/bodgit/sevenzip"
)

// LoaderName is the SKSE loader executable installed next to SkyrimSE.exe.
const LoaderName = "skse64_loader.exe"

// RootItemID is the id of the managed game-root item that holds SKSE's
// game-root files (loader + runtime DLL + readmes) under <modsDir>\.root\skse.
// It's deployed/removed per pack by the rootmods reconcile, so SKSE can be
// toggled per pack just like an ENB.
const RootItemID = "skse"

const siteURL = "https://skse.silverlock.org/"

// userAgent — silverlock rejects the default Go user agent.
const userAgent = "SkyrimModLoader/1.0 (+https://github.com/)"

// Release describes which SKSE build matches a given Skyrim runtime.
type Release struct {
	GameVersion string // detected SkyrimSE.exe version, e.g. "1.6.1170.0"
	Build       string // SKSE build, e.g. "2.2.6"
	URL         string // direct .7z download URL
	Branch      string // "SE" (1.5.97) or "AE" (1.6.x) — for the user's benefit
	Note        string // human-readable guidance
}

// LoaderPath returns where the SKSE loader lives for a game install.
func LoaderPath(gamePath string) string {
	return filepath.Join(gamePath, LoaderName)
}

// IsInstalled reports whether skse64_loader.exe is present in the game folder.
func IsInstalled(gamePath string) bool {
	_, err := os.Stat(LoaderPath(gamePath))
	return err == nil
}

// OwnsRootName reports whether a top-level game-folder entry was placed there by
// SKSE (the loader, the version-stamped runtime DLL, or the bundled readmes).
// Used both to classify the game-root scan and to count SKSE's deployed files.
func OwnsRootName(name string) bool {
	l := strings.ToLower(name)
	switch l {
	case "skse64_loader.exe", "skse64_readme.txt", "skse64_whatsnew.txt":
		return true
	}
	// Runtime DLL is version-stamped, e.g. skse64_1_6_1170.dll.
	return strings.HasPrefix(l, "skse64_") && strings.HasSuffix(l, ".dll")
}

// InstalledFiles returns the SKSE-owned files currently present at the top level
// of the game folder, so callers can report how many files SKSE deployed.
func InstalledFiles(gamePath string) []string {
	entries, err := os.ReadDir(gamePath)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && OwnsRootName(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}

// Known-good fallbacks if scraping the site fails. Build numbers map to the
// filename form skse64_<major>_<minor:02>_<patch:02>.7z.
var fallback = map[string]Release{
	"SE": {Build: "2.0.20", URL: "https://skse.silverlock.org/beta/skse64_2_00_20.7z", Branch: "SE"},
	"AE": {Build: "2.2.6", URL: "https://skse.silverlock.org/beta/skse64_2_02_06.7z", Branch: "AE"},
}

// Resolve determines the SKSE release to install for a given Skyrim version.
// It first scrapes the official site for the current archive links (so it keeps
// working as new builds ship) and falls back to known URLs if that fails.
func Resolve(gameVersion string) (Release, error) {
	branch := "AE"
	if strings.HasPrefix(gameVersion, "1.5") {
		branch = "SE"
	}

	rel := fallback[branch]
	rel.GameVersion = gameVersion
	rel.Branch = branch

	if build, url, err := scrapeLatest(branch); err == nil && url != "" {
		rel.Build = build
		rel.URL = url
	}

	if branch == "SE" {
		rel.Note = "Skyrim SE 1.5.97 (\"Special Edition\") detected — installing the classic SE build of SKSE."
	} else {
		rel.Note = "Skyrim AE 1.6.x detected — installing the current SKSE build. If Steam recently updated Skyrim and the game won't start, SKSE may not have a matching build yet."
	}
	return rel, nil
}

var archiveRe = regexp.MustCompile(`(?i)(?:href=")?((?:https?://[^"]+/)?(?:beta/)?skse64_(\d+)_(\d+)_(\d+)\.7z)`)

// scrapeLatest fetches the SKSE front page and extracts archive links, choosing
// the right one for the branch: classic SE wants the 2.0.x line, AE wants the
// highest version available.
func scrapeLatest(branch string) (build, url string, err error) {
	body, err := httpGet(siteURL, 15*time.Second)
	if err != nil {
		return "", "", err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, 1<<20))
	if err != nil {
		return "", "", err
	}

	type cand struct {
		url        string
		a, b, c    int
	}
	var cands []cand
	for _, m := range archiveRe.FindAllStringSubmatch(string(data), -1) {
		u := m[1]
		if !strings.HasPrefix(u, "http") {
			u = strings.TrimSuffix(siteURL, "/") + "/" + strings.TrimPrefix(u, "/")
		}
		cands = append(cands, cand{u, atoi(m[2]), atoi(m[3]), atoi(m[4])})
	}
	if len(cands) == 0 {
		return "", "", fmt.Errorf("no SKSE archives found on %s", siteURL)
	}

	// Sort ascending by version.
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].a != cands[j].a {
			return cands[i].a < cands[j].a
		}
		if cands[i].b != cands[j].b {
			return cands[i].b < cands[j].b
		}
		return cands[i].c < cands[j].c
	})

	var chosen cand
	if branch == "SE" {
		// Classic SE: the 2.0.x line. Pick the lowest 2.0.x, else the lowest overall.
		chosen = cands[0]
		for _, c := range cands {
			if c.a == 2 && c.b == 0 {
				chosen = c
				break
			}
		}
	} else {
		// AE / current: highest version.
		chosen = cands[len(cands)-1]
	}
	return fmt.Sprintf("%d.%d.%d", chosen.a, chosen.b, chosen.c), chosen.url, nil
}

// Download fetches the SKSE archive to destDir and returns the file path.
func Download(url, destDir string) (string, error) {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	body, err := httpGet(url, 5*time.Minute)
	if err != nil {
		return "", err
	}
	defer body.Close()

	name := filepath.Base(url)
	if name == "" || name == "." || name == "/" {
		name = "skse64.7z"
	}
	out := filepath.Join(destDir, name)
	f, err := os.Create(out)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := io.Copy(f, body); err != nil {
		return "", fmt.Errorf("download %s: %w", url, err)
	}
	return out, nil
}

// Install extracts the SKSE distribution archive into gamePath, placing
// skse64_loader.exe, the runtime DLL, and the SKSE scripts where the game
// expects them. Returns the installed loader path.
func Install(archivePath, gamePath string) (string, error) {
	switch strings.ToLower(filepath.Ext(archivePath)) {
	case ".7z":
		return install7z(archivePath, gamePath)
	default:
		return "", fmt.Errorf("unsupported archive type: %s", filepath.Ext(archivePath))
	}
}

func install7z(archivePath, gamePath string) (string, error) {
	if err := extract7z(archivePath, func(rel string) (string, bool) {
		return filepath.Join(gamePath, rel), true
	}); err != nil {
		return "", err
	}
	loader := LoaderPath(gamePath)
	if _, err := os.Stat(loader); err != nil {
		return "", fmt.Errorf("extraction finished but %s is missing", loader)
	}
	return loader, nil
}

// InstallSplit extracts an SKSE distribution, routing the game-root files
// (loader, runtime DLL, readmes) into storeDir and the Data\ payload (papyrus
// scripts) into gamePath\Data. The root files are managed per-pack via the
// rootmods reconcile, so SKSE can be toggled per pack; the Data scripts are
// version-matched and inert without the loader, so they live permanently in the
// real Data folder (installed once, shared by every pack).
func InstallSplit(archivePath, storeDir, gamePath string) error {
	sawLoader := false
	if err := extract7z(archivePath, func(rel string) (string, bool) {
		first := strings.SplitN(rel, string(filepath.Separator), 2)[0]
		if strings.EqualFold(first, "Data") {
			return filepath.Join(gamePath, rel), true
		}
		if strings.EqualFold(rel, LoaderName) {
			sawLoader = true
		}
		return filepath.Join(storeDir, rel), true
	}); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(storeDir, LoaderName)); err != nil {
		if !sawLoader {
			return fmt.Errorf("extraction finished but %s is missing from the store", LoaderName)
		}
		return err
	}
	return nil
}

// extract7z opens an SKSE .7z, strips the wrapper folder, skips the bundled
// src\ tree, guards against path traversal, and for each remaining file asks
// route() where it should go (a destination path and whether to extract it).
func extract7z(archivePath string, route func(rel string) (dest string, ok bool)) error {
	r, err := sevenzip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open archive: %w", err)
	}
	defer r.Close()

	// SKSE archives wrap everything in a top-level folder (e.g.
	// "skse64_2_02_06/..."). Find the loader to learn that prefix, then strip it.
	prefix := ""
	for _, f := range r.File {
		if strings.EqualFold(filepath.Base(f.Name), LoaderName) {
			prefix = strings.TrimSuffix(f.Name, filepath.Base(f.Name))
			break
		}
	}
	if prefix == "" && !hasLoader(r.File) {
		return fmt.Errorf("%s not found in archive — is this an SKSE download?", LoaderName)
	}

	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		rel := f.Name
		if prefix != "" {
			if !strings.HasPrefix(rel, prefix) {
				continue // outside the SKSE root (readme at archive root, etc.)
			}
			rel = strings.TrimPrefix(rel, prefix)
		}
		rel = filepath.FromSlash(rel)
		// Guard against path traversal.
		if rel == "" || strings.Contains(rel, "..") {
			continue
		}
		// SKSE archives bundle their own source under src\ — it doesn't belong
		// in the game folder (manual installs skip it too).
		if first := strings.SplitN(rel, string(filepath.Separator), 2)[0]; strings.EqualFold(first, "src") {
			continue
		}
		dest, ok := route(rel)
		if !ok {
			continue
		}
		if err := extractOne(f, dest); err != nil {
			return err
		}
	}
	return nil
}

func extractOne(f *sevenzip.File, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("read %s: %w", f.Name, err)
	}
	defer rc.Close()

	out, err := os.Create(dest)
	if err != nil {
		return fmt.Errorf("write %s: %w", dest, err)
	}
	defer out.Close()
	if _, err := io.Copy(out, rc); err != nil {
		return fmt.Errorf("extract %s: %w", f.Name, err)
	}
	return nil
}

func hasLoader(files []*sevenzip.File) bool {
	for _, f := range files {
		if strings.EqualFold(filepath.Base(f.Name), LoaderName) {
			return true
		}
	}
	return false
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

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return n
		}
		n = n*10 + int(c-'0')
	}
	return n
}
