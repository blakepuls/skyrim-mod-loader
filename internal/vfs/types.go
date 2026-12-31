package vfs

// FileEntry maps one virtual Data-relative path (lowercase) to the absolute
// real path of the winning mod file.
type FileEntry struct {
	VirtualPath string // e.g. "textures\\landscape\\dirt01.dds"
	RealPath    string // e.g. "C:\\mods\\noble_skyrim\\textures\\landscape\\dirt01.dds"
}

// ModDirEntry represents one mod's root directory for directory enumeration.
type ModDirEntry struct {
	Priority uint32 // lower = higher priority
	Path     string // absolute path to the mod root (== virtual Data dir)
}

// Map is the complete virtual file system mapping for one deploy.
type Map struct {
	GameDataPath string
	// OverwritePath is the writable directory that captures writes the game or a
	// tool makes under Data\ (so they don't pollute the real game folder or
	// mutate mod sources). Empty disables write capture.
	OverwritePath string
	Files         []FileEntry
	ModDirs       []ModDirEntry
}
