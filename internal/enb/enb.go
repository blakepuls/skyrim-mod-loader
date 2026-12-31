// Package enb handles downloading and installing the ENBSeries binary wrapper
// for Skyrim Special Edition. Presets remain ordinary game-root mods; this
// package installs only the official ENB runtime DLLs.
package enb

import (
	"archive/zip"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	ItemID      = "ENBSeries Library"
	PageURL     = "http://enbdev.com/download_mod_tesskyrimse.html"
	fallbackVer = "0503"
	userAgent   = "SkyrimModLoader/1.0 (+https://github.com/)"
)

var LibraryFiles = []string{"d3d11.dll", "d3dcompiler_46e.dll"}

type Release struct {
	Version string
	Code    string
	URL     string
	Note    string
}

// Resolve finds the newest ENBSeries Skyrim SE archive from the official ENBDev
// page. If the page cannot be read, it returns a known fallback URL so the
// installer can still try the direct archive path.
func Resolve() (Release, error) {
	rel := releaseFromCode(fallbackVer)
	rel.Note = "Using fallback ENBSeries archive URL because the ENBDev page could not be checked."

	body, err := httpGet(PageURL, 15*time.Second)
	if err != nil {
		return rel, nil
	}
	defer body.Close()

	data, err := io.ReadAll(io.LimitReader(body, 1<<20))
	if err != nil {
		return rel, nil
	}

	code := latestCode(string(data))
	if code == "" {
		return rel, nil
	}
	rel = releaseFromCode(code)
	rel.Note = "Official ENBSeries binary wrapper for Skyrim Special Edition."
	return rel, nil
}

var archiveRe = regexp.MustCompile(`(?i)(?:enbseries_skyrimse_v|mod_tesskyrimse_v)(\d{3,5})`)

func latestCode(page string) string {
	matches := archiveRe.FindAllStringSubmatch(page, -1)
	if len(matches) == 0 {
		return ""
	}
	codes := make([]string, 0, len(matches))
	seen := map[string]bool{}
	for _, m := range matches {
		if len(m) < 2 || seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		codes = append(codes, m[1])
	}
	sort.Slice(codes, func(i, j int) bool {
		return codeNumber(codes[i]) < codeNumber(codes[j])
	})
	return codes[len(codes)-1]
}

func releaseFromCode(code string) Release {
	return Release{
		Version: "v" + versionFromCode(code),
		Code:    code,
		URL:     fmt.Sprintf("http://enbdev.com/enbseries_skyrimse_v%s.zip", code),
	}
}

func versionFromCode(code string) string {
	n := codeNumber(code)
	if n >= 1000 {
		return fmt.Sprintf("%d.%03d", n/1000, n%1000)
	}
	return fmt.Sprintf("0.%03d", n)
}

func codeNumber(code string) int {
	n, _ := strconv.Atoi(code)
	return n
}

// Download fetches the ENBSeries archive to destDir and returns the file path.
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
		name = "enbseries_skyrimse.zip"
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

// Install extracts only the wrapper DLLs into dstDir. It deliberately skips
// injector files, readmes, and preset/config files.
func Install(archivePath, dstDir string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open archive: %w", err)
	}
	defer zr.Close()

	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return err
	}
	for _, name := range LibraryFiles {
		f := findLibraryFile(zr.File, name)
		if f == nil {
			return fmt.Errorf("%s not found in ENBSeries archive", name)
		}
		if err := extractFixed(f, filepath.Join(dstDir, name)); err != nil {
			return err
		}
	}
	return nil
}

func IsInstalled(dir string) bool {
	for _, name := range LibraryFiles {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			return false
		}
	}
	return true
}

func findLibraryFile(files []*zip.File, name string) *zip.File {
	want := strings.ToLower(name)
	var wrapperFallback *zip.File
	var basenameFallback *zip.File
	for _, f := range files {
		if f.FileInfo().IsDir() {
			continue
		}
		n := strings.ToLower(filepath.ToSlash(f.Name))
		if n == "wrapperversion/"+want {
			return f
		}
		if filepath.Base(n) != want {
			continue
		}
		if strings.Contains(n, "wrapper") && wrapperFallback == nil {
			wrapperFallback = f
		}
		if basenameFallback == nil {
			basenameFallback = f
		}
	}
	if wrapperFallback != nil {
		return wrapperFallback
	}
	return basenameFallback
}

func extractFixed(f *zip.File, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("read %s: %w", f.Name, err)
	}
	defer rc.Close()

	out, err := os.Create(dst)
	if err != nil {
		return fmt.Errorf("write %s: %w", dst, err)
	}
	defer out.Close()
	if _, err := io.Copy(out, rc); err != nil {
		return fmt.Errorf("extract %s: %w", f.Name, err)
	}
	return nil
}

func httpGet(url string, timeout time.Duration) (io.ReadCloser, error) {
	client := &http.Client{Timeout: timeout}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", PageURL)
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
