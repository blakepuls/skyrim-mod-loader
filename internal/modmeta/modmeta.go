// Package modmeta persists per-mod provenance: where a mod came from (Nexus
// mod/file IDs, version), how it was installed (archive name + hash, FOMOD
// selection), and update-tracking state. Records live as one JSON file per mod
// under <appData>\SkyrimModLoader\mods\<id>.json, keyed by the mod's folder name
// (the same stable ID the scanner and profiles use).
//
// This record is the keystone for three features:
//   - update checking (Nexus provenance + LatestFileID),
//   - re-grabbing/updating via Nexus (mod/file IDs),
//   - self-contained modpack export (the record serializes straight into the
//     pack manifest, and ArchiveHash gives integrity on import).
package modmeta

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Source identifies where a mod's files originated.
type Source string

const (
	// SourceNexus means the mod has Nexus provenance (mod/file IDs known), so it
	// can be update-checked and re-downloaded.
	SourceNexus Source = "nexus"
	// SourceLocal means the mod was installed from a local archive/folder with no
	// known origin. Its ArchiveHash can still be used for md5 backfill against
	// Nexus to upgrade it to SourceNexus later.
	SourceLocal Source = "local"
)

// HashRef is a content hash with its algorithm, so the format can evolve
// (md5 today for Nexus md5_search; sha256 later for export integrity).
type HashRef struct {
	Algo  string `json:"algo"`  // "md5" | "sha256"
	Value string `json:"value"` // lowercase hex
}

// Meta is one mod's provenance + install record.
type Meta struct {
	ID   string `json:"id"`   // = mod folder name (stable identifier)
	Name string `json:"name"` // display name (Nexus name if known, else folder name)

	Source Source `json:"source"`

	// --- Nexus provenance (zero/empty when Source != nexus or unknown) ---
	GameDomain string `json:"gameDomain,omitempty"` // e.g. "skyrimspecialedition"
	ModID      int    `json:"modId,omitempty"`
	FileID     int    `json:"fileId,omitempty"`
	Version    string `json:"version,omitempty"`
	Author     string `json:"author,omitempty"`
	Category   string `json:"category,omitempty"`

	// --- Install record ---
	ArchiveName    string    `json:"archiveName,omitempty"` // original archive filename
	ArchiveHash    *HashRef  `json:"archiveHash,omitempty"` // for md5 backfill + export integrity
	ArchiveSize    int64     `json:"archiveSize,omitempty"`
	FomodSelection []string  `json:"fomodSelection,omitempty"` // selected option IDs, for reproducible reinstall
	InstalledAt    time.Time `json:"installedAt"`
	UpdatedAt      time.Time `json:"updatedAt,omitempty"`

	// --- Update tracking (filled by the Nexus slice) ---
	LatestFileID  int       `json:"latestFileId,omitempty"`
	LatestVersion string    `json:"latestVersion,omitempty"`
	CheckedAt     time.Time `json:"checkedAt,omitempty"`

	Endorsed bool `json:"endorsed,omitempty"`
}

// UpdateAvailable reports whether a newer Nexus file is known for this mod.
func (m Meta) UpdateAvailable() bool {
	return m.Source == SourceNexus && m.LatestFileID != 0 && m.LatestFileID != m.FileID
}

// Store reads/writes per-mod metadata JSON under <root>\mods.
type Store struct {
	dir string
}

// NewStore returns a metadata store rooted at <appDataRoot>\mods, creating the
// directory. appDataRoot is the same root the profile store uses.
func NewStore(appDataRoot string) (*Store, error) {
	dir := filepath.Join(appDataRoot, "mods")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

// Dir is the directory holding metadata files.
func (s *Store) Dir() string { return s.dir }

func (s *Store) path(id string) string {
	return filepath.Join(s.dir, sanitizeID(id)+".json")
}

// Load returns the metadata for a mod id, and false if none is recorded.
func (s *Store) Load(id string) (Meta, bool) {
	data, err := os.ReadFile(s.path(id))
	if err != nil {
		return Meta{}, false
	}
	var m Meta
	if json.Unmarshal(data, &m) != nil {
		return Meta{}, false
	}
	if m.ID == "" {
		m.ID = id
	}
	return m, true
}

// Save persists a metadata record (atomic write via temp + rename).
func (s *Store) Save(m Meta) error {
	if m.ID == "" {
		return os.ErrInvalid
	}
	if m.Source == "" {
		m.Source = SourceLocal
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	p := s.path(m.ID)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Delete removes a mod's metadata (no error if absent).
func (s *Store) Delete(id string) error {
	err := os.Remove(s.path(id))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// All returns every recorded metadata entry keyed by mod id.
func (s *Store) All() map[string]Meta {
	out := map[string]Meta{}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".json")
		if m, ok := s.Load(id); ok {
			out[m.ID] = m
		}
	}
	return out
}

// sanitizeID keeps metadata filenames safe even if a mod folder name contains
// path separators or other awkward characters. Mod folder names are normally
// already filesystem-safe, so this is defensive.
func sanitizeID(id string) string {
	repl := func(r rune) rune {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			return '_'
		}
		return r
	}
	return strings.Map(repl, id)
}

// HashFileMD5 streams a file and returns its MD5 (lowercase hex) and size.
// MD5 is what Nexus's md5_search endpoint expects for provenance backfill.
func HashFileMD5(path string) (*HashRef, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()

	h := md5.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return nil, 0, err
	}
	return &HashRef{Algo: "md5", Value: hex.EncodeToString(h.Sum(nil))}, n, nil
}
