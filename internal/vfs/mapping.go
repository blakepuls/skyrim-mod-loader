package vfs

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ModInput is the caller-provided description of one mod.
type ModInput struct {
	ID       string
	Path     string // absolute path to the mod's root directory
	Priority int    // lower = higher priority (wins conflicts)
	Enabled  bool
}

// BuildMap walks all enabled mods in priority order and builds the complete
// virtual file map.  Higher-priority mods (lower Priority value) win conflicts.
func BuildMap(gameDataPath string, mods []ModInput) (*Map, error) {
	// Work highest-priority first; first writer for a given key wins.
	sorted := make([]ModInput, 0, len(mods))
	for _, m := range mods {
		if m.Enabled {
			sorted = append(sorted, m)
		}
	}
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Priority < sorted[j].Priority
	})

	// virtual lowercase path -> real absolute path
	fileMap := make(map[string]string, 1024)

	for _, mod := range sorted {
		root := filepath.Clean(mod.Path)
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				return nil
			}
			// Use backslash-separated lowercase as the virtual key
			virt := strings.ToLower(filepath.FromSlash(rel))
			if _, exists := fileMap[virt]; !exists {
				fileMap[virt] = path
			}
			return nil
		})
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	}

	files := make([]FileEntry, 0, len(fileMap))
	for virt, real := range fileMap {
		files = append(files, FileEntry{VirtualPath: virt, RealPath: real})
	}
	// Stable sort for deterministic shared-memory layout
	sort.Slice(files, func(i, j int) bool {
		return files[i].VirtualPath < files[j].VirtualPath
	})

	modDirs := make([]ModDirEntry, 0, len(sorted))
	for _, mod := range sorted {
		modDirs = append(modDirs, ModDirEntry{
			Priority: uint32(mod.Priority),
			Path:     filepath.Clean(mod.Path),
		})
	}

	return &Map{
		GameDataPath: filepath.Clean(gameDataPath),
		Files:        files,
		ModDirs:      modDirs,
	}, nil
}
