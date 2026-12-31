// Package gamefind locates a Skyrim Special Edition install on the machine,
// primarily by walking the user's Steam libraries.
package gamefind

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// gameExe is the file that confirms a folder is the SE/AE install.
const gameExe = "SkyrimSE.exe"

// steamFolderName is the install subfolder Steam uses for Skyrim SE/AE.
const steamFolderName = "Skyrim Special Edition"

// FindSkyrimSE returns the absolute path to the Skyrim Special Edition folder
// (the one containing SkyrimSE.exe), or ("", false) if it can't be found.
func FindSkyrimSE() (string, bool) {
	var candidates []string

	for _, lib := range steamLibraries() {
		candidates = append(candidates,
			filepath.Join(lib, "steamapps", "common", steamFolderName))
	}
	candidates = append(candidates, commonFallbacks()...)

	seen := map[string]bool{}
	for _, c := range candidates {
		c = filepath.Clean(c)
		if seen[strings.ToLower(c)] {
			continue
		}
		seen[strings.ToLower(c)] = true
		if fileExists(filepath.Join(c, gameExe)) {
			return c, true
		}
	}
	return "", false
}

// steamLibraries returns every Steam library root (each containing a steamapps
// folder), discovered from the registry + libraryfolders.vdf.
func steamLibraries() []string {
	root := steamRoot()
	if root == "" {
		return nil
	}
	libs := []string{root}

	// Steam lists extra library drives in libraryfolders.vdf (location moved
	// over the years — check both).
	for _, vdf := range []string{
		filepath.Join(root, "steamapps", "libraryfolders.vdf"),
		filepath.Join(root, "config", "libraryfolders.vdf"),
	} {
		libs = append(libs, parseLibraryFolders(vdf)...)
	}
	return libs
}

// steamRoot reads the Steam install directory from the registry.
func steamRoot() string {
	// Current user first (most reliable).
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE); err == nil {
		defer k.Close()
		if v, _, err := k.GetStringValue("SteamPath"); err == nil && v != "" {
			return filepath.Clean(filepath.FromSlash(v))
		}
	}
	// Machine-wide fallback (64-bit view of a 32-bit key).
	for _, path := range []string{`SOFTWARE\WOW6432Node\Valve\Steam`, `SOFTWARE\Valve\Steam`} {
		if k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE); err == nil {
			defer k.Close()
			if v, _, err := k.GetStringValue("InstallPath"); err == nil && v != "" {
				return filepath.Clean(filepath.FromSlash(v))
			}
		}
	}
	return ""
}

var vdfPathRe = regexp.MustCompile(`(?i)"path"\s+"((?:[^"\\]|\\.)*)"`)

// parseLibraryFolders extracts "path" entries from a libraryfolders.vdf.
func parseLibraryFolders(vdfPath string) []string {
	data, err := os.ReadFile(vdfPath)
	if err != nil {
		return nil
	}
	var out []string
	for _, m := range vdfPathRe.FindAllStringSubmatch(string(data), -1) {
		// VDF escapes backslashes as "\\".
		p := strings.ReplaceAll(m[1], `\\`, `\`)
		out = append(out, filepath.Clean(p))
	}
	return out
}

// commonFallbacks lists default install spots to probe when Steam lookup fails.
func commonFallbacks() []string {
	var out []string
	for _, drive := range []string{"C:", "D:", "E:", "F:"} {
		out = append(out,
			filepath.Join(drive+`\`, "Program Files (x86)", "Steam", "steamapps", "common", steamFolderName),
			filepath.Join(drive+`\`, "Steam", "steamapps", "common", steamFolderName),
			filepath.Join(drive+`\`, "SteamLibrary", "steamapps", "common", steamFolderName),
			filepath.Join(drive+`\`, "Games", "Steam", "steamapps", "common", steamFolderName),
		)
	}
	// GOG (Anniversary Edition ships SkyrimSE.exe too).
	out = append(out,
		`C:\Program Files (x86)\GOG Galaxy\Games\Skyrim Anniversary Edition`,
		`C:\GOG Games\Skyrim Anniversary Edition`,
	)
	return out
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
