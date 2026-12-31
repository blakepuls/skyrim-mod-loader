// Package scanner discovers mods on disk. A mod is a direct subfolder of the
// mods directory whose contents mirror the game's Data layout (MO2 style).
package scanner

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ScannedMod is one mod folder found on disk.
type ScannedMod struct {
	ID    string   // folder name (stable identifier)
	Name  string   // display name (folder name as-is)
	Path  string   // absolute path to the mod root
	Files []string // Data-relative paths, lowercase, backslash-separated
}

// Plugins returns the root-level plugin files (esp/esm/esl) of the mod,
// with their on-disk casing.
func (m *ScannedMod) Plugins() []string {
	entries, err := os.ReadDir(m.Path)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if IsPlugin(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}

// Archives returns the root-level Bethesda archive files (.bsa) of the mod,
// with their on-disk casing.
func (m *ScannedMod) Archives() []string {
	entries, err := os.ReadDir(m.Path)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if strings.EqualFold(filepath.Ext(e.Name()), ".bsa") {
			out = append(out, e.Name())
		}
	}
	return out
}

// IsPlugin reports whether name is a Bethesda plugin file.
func IsPlugin(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".esp", ".esm", ".esl":
		return true
	}
	return false
}

// Scan walks modsDir and returns one ScannedMod per subfolder, sorted by
// folder name. Files of each mod are enumerated recursively.
func Scan(modsDir string) ([]ScannedMod, error) {
	entries, err := os.ReadDir(modsDir)
	if err != nil {
		return nil, err
	}

	var mods []ScannedMod
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		// Skip hidden/utility folders
		if strings.HasPrefix(e.Name(), ".") || strings.EqualFold(e.Name(), "profiles") {
			continue
		}
		root := filepath.Join(modsDir, e.Name())
		files := listFiles(root)
		mods = append(mods, ScannedMod{
			ID:    e.Name(),
			Name:  e.Name(),
			Path:  root,
			Files: files,
		})
	}
	sort.Slice(mods, func(i, j int) bool {
		return strings.ToLower(mods[i].ID) < strings.ToLower(mods[j].ID)
	})
	return mods, nil
}

// listFiles returns all files under root as lowercase Data-relative paths.
func listFiles(root string) []string {
	var files []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return nil
		}
		files = append(files, strings.ToLower(filepath.FromSlash(rel)))
		return nil
	})
	return files
}
