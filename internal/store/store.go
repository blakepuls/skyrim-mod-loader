// Package store persists app configuration and profiles inside a relocatable
// "instance" folder, laid out like a Mod Organizer 2 portable instance so the
// whole modding ecosystem (MO2 itself, DynDOLOD, PGPatcher, xEdit, LOOT) can
// read it directly.
//
// The instance root holds the user-facing MO2 layout (mods\, profiles\,
// ModOrganizer.ini); app-private state that MO2 doesn't know about lives under
// <instance>\.sml (config.json, profiles, inis, overwrite, the pack VCS, …).
// The active instance's absolute path is recorded in a tiny pointer file under
// %APPDATA% so the instance can move drives without an env var, and so config —
// which lives inside the instance — isn't needed to find the instance.
package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Config is everything global to the app (not per-profile).
type Config struct {
	GamePath      string `json:"gamePath"`
	ModsDir       string `json:"modsDir"`
	SkseExe       string `json:"skseExe"`
	ProfilesDir   string `json:"profilesDir"` // unused for storage location; kept for UI compat
	ActiveProfile string `json:"activeProfile"`
	LogFull       bool   `json:"logFull"`     // full-depth VFS hook logging (vs. relevant-only)
	NexusAPIKey   string `json:"nexusApiKey"` // personal API key for Nexus downloads/updates
	Tools         []Tool `json:"tools"`       // registered external tools (LOOT, xEdit, DynDOLOD, …)
}

// Tool is a registered external modding tool the loader can launch (optionally
// inside the VFS). It mirrors tools.Tool; kept here so the store stays free of
// a dependency on the tools package and the JSON shape is owned in one place.
type Tool struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Exe        string `json:"exe"`
	Args       string `json:"args"`
	WorkingDir string `json:"workingDir"`
	UseVfs     bool   `json:"useVfs"`
}

// ModState is one mod's per-profile state. Order in the slice = priority
// (index 0 = highest priority, wins conflicts).
type ModState struct {
	ID      string `json:"id"` // mod folder name
	Enabled bool   `json:"enabled"`
}

// Profile is one named mod configuration.
type Profile struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Mods       []ModState `json:"mods"`
	Plugins    []string   `json:"plugins"`    // plugin (esp/esm/esl) load order
	RootMods   []ModState `json:"rootMods"`   // game-root mods (ENB/ReShade/preloaders)
	Background string     `json:"background"` // basename of the pack's background image under backgrounds/
	LastMode   string     `json:"lastMode"`   // last view used for this pack: "player" | "dev"
}

// Store reads/writes app state inside an instance. instance is the instance
// root (MO2 layout); root is <instance>\.sml, where app-private JSON lives.
type Store struct {
	instance string
	root     string
}

// New opens the active instance (creating the default one on first run) and
// migrates any pre-instance %APPDATA% store into it.
func New() (*Store, error) {
	inst, err := resolveInstanceRoot()
	if err != nil {
		return nil, err
	}
	return openInstance(inst)
}

func openInstance(inst string) (*Store, error) {
	s := &Store{instance: inst, root: filepath.Join(inst, dotSml)}
	if err := os.MkdirAll(filepath.Join(s.root, "profiles"), 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(s.root, "backgrounds"), 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(inst, "mods"), 0o755); err != nil {
		return nil, err
	}
	migrateLegacyAppState(s.root)
	s.migrateProfileInis()
	s.migrateLegacyModmeta()
	return s, nil
}

// migrateLegacyModmeta recovers per-mod provenance (the modmeta JSON the
// metadata store keeps under <root>\mods) that a pre-instance build left at
// %APPDATA%\SkyrimModLoader\mods. The original app-state migration omitted it, so
// on instances created before this fix the records were stranded — no meta.ini,
// no update checks. Idempotent: only runs when the instance has no provenance yet.
func (s *Store) migrateLegacyModmeta() {
	legacy, err := legacyRoot()
	if err != nil {
		return
	}
	src := filepath.Join(legacy, "mods")
	dst := filepath.Join(s.root, "mods")
	if sameDir(src, dst) || !dirEmptyOrMissing(dst) {
		return
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		_ = os.Rename(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name()))
	}
}

func dirEmptyOrMissing(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return true
	}
	return len(entries) == 0
}

// migrateProfileInis moves per-pack INIs from the old <.sml>\inis\<id> location
// into the pack's MO2 profile dir (<instance>\profiles\<id>), so the instance
// matches a real MO2 instance. Idempotent; never clobbers an existing file. The
// "_default" baseline stays under .sml (it isn't a profile).
func (s *Store) migrateProfileInis() {
	inisRoot := filepath.Join(s.root, "inis")
	entries, err := os.ReadDir(inisRoot)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "_default" {
			continue
		}
		src := filepath.Join(inisRoot, e.Name())
		dst := s.ProfileDir(e.Name())
		if err := os.MkdirAll(dst, 0o755); err != nil {
			continue
		}
		files, _ := os.ReadDir(src)
		for _, f := range files {
			if f.IsDir() {
				continue
			}
			target := filepath.Join(dst, f.Name())
			if fileExists(target) {
				continue
			}
			_ = os.Rename(filepath.Join(src, f.Name()), target)
		}
	}
}

const dotSml = ".sml"

// appDataDir returns %APPDATA% (or a home-relative fallback). The instance
// pointer and the legacy pre-instance store both live under here.
func appDataDir() (string, error) {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		appData = filepath.Join(home, "AppData", "Roaming")
	}
	return appData, nil
}

// pointerPath is the file recording the active instance's absolute path.
func pointerPath() (string, error) {
	appData, err := appDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(appData, "SkyrimModLoader", "instance.txt"), nil
}

// legacyRoot is where the pre-instance build kept its store (config.json,
// profiles\, inis\, …) — directly under %APPDATA%\SkyrimModLoader.
func legacyRoot() (string, error) {
	appData, err := appDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(appData, "SkyrimModLoader"), nil
}

// resolveInstanceRoot picks the active instance: an explicit SML_INSTANCE
// override (tests, power users), else the pointer file, else the default
// %USERPROFILE%\SkyrimModLoader. Anchoring the pointer/default to %APPDATA%
// keeps tests that override APPDATA fully isolated.
func resolveInstanceRoot() (string, error) {
	if env := strings.TrimSpace(os.Getenv("SML_INSTANCE")); env != "" {
		return env, nil
	}
	if ptr, err := pointerPath(); err == nil {
		if data, rerr := os.ReadFile(ptr); rerr == nil {
			if p := strings.TrimSpace(string(data)); p != "" {
				return p, nil
			}
		}
	}
	return defaultInstanceRoot()
}

func defaultInstanceRoot() (string, error) {
	// In tests APPDATA is a temp dir; default the instance beside it so nothing
	// touches the real home. In production this resolves to %USERPROFILE%.
	if env := strings.TrimSpace(os.Getenv("SML_INSTANCE_DEFAULT")); env != "" {
		return env, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "SkyrimModLoader"), nil
}

// SetInstancePointer records inst as the active instance for next launch.
func SetInstancePointer(inst string) error {
	ptr, err := pointerPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(ptr), 0o755); err != nil {
		return err
	}
	return os.WriteFile(ptr, []byte(inst), 0o644)
}

func (s *Store) Root() string { return s.root }

// InstanceRoot is the instance folder (the MO2-layout portable root).
func (s *Store) InstanceRoot() string { return s.instance }

// ModsDir is the instance's mods folder (<instance>\mods), the MO2 mod_directory.
func (s *Store) ModsDir() string { return filepath.Join(s.instance, "mods") }

// BackgroundsDir is where per-pack background images are stored.
func (s *Store) BackgroundsDir() string { return filepath.Join(s.root, "backgrounds") }

// IniDir is where a pack's own Skyrim.ini / SkyrimPrefs.ini live — its MO2
// profile directory, exactly like a real MO2 instance keeps per-profile INIs.
// Switching packs deploys that pack's copy into the game's Documents folder.
func (s *Store) IniDir(profileID string) string {
	return s.ProfileDir(profileID)
}

// DefaultIniDir holds the baseline INIs used to seed packs that have none yet
// (captured from the user's Documents INIs the first time the loader runs).
func (s *Store) DefaultIniDir() string {
	return filepath.Join(s.root, "inis", "_default")
}

// OverwriteDir is a pack's writable "overwrite" directory: the VFS captures any
// writes the game or a tool makes under Data\ here, keeping the real game folder
// and mod sources untouched. Per-pack, mirroring the per-pack INI/SKSE model.
func (s *Store) OverwriteDir(profileID string) string {
	if profileID == "" {
		profileID = "default"
	}
	return filepath.Join(s.root, "overwrite", profileID)
}

// GenDir is a pack's generated-output area: the home for output that external
// generator tools (PGPatcher, DynDOLOD, BodySlide, …) explicitly write, one
// subfolder per tool (e.g. gen/<id>/PGPatcher). Kept separate from OverwriteDir
// because those tools demand an output folder that contains *only* their own
// files — the overwrite is a shared write-capture sink (game + SKSE + tools), so
// it can never satisfy that. The loader folds each non-empty subfolder into the
// VFS as a top-priority overlay so the generated assets load in-game.
func (s *Store) GenDir(profileID string) string {
	if profileID == "" {
		profileID = "default"
	}
	return filepath.Join(s.root, "gen", profileID)
}

// ActiveOutputLink is a stable path that the app keeps pointed (via a Windows
// directory junction) at the active pack's GenDir, repointing it on every pack
// switch and launch. A tool's Output Location is set once to a subfolder of this
// (e.g. <link>\PGPatcher) and its output always lands in whichever pack is
// currently active — per-pack isolation without re-pointing each tool by hand.
func (s *Store) ActiveOutputLink() string {
	return filepath.Join(s.root, "output-active")
}

func (s *Store) configPath() string { return filepath.Join(s.root, "config.json") }

func (s *Store) profilePath(id string) string {
	return filepath.Join(s.root, "profiles", id+".json")
}

// LoadConfig returns the persisted config, or sensible defaults on first run.
func (s *Store) LoadConfig() Config {
	cfg := defaultConfig()
	data, err := os.ReadFile(s.configPath())
	if err == nil {
		_ = json.Unmarshal(data, &cfg)
	}
	if cfg.ActiveProfile == "" {
		cfg.ActiveProfile = "default"
	}
	// Fresh installs (and configs predating the mods field) default to the
	// instance's own mods folder, so a new instance is self-contained.
	if strings.TrimSpace(cfg.ModsDir) == "" {
		cfg.ModsDir = s.ModsDir()
	}
	return cfg
}

func (s *Store) SaveConfig(cfg Config) error {
	return writeJSON(s.configPath(), cfg)
}

func defaultConfig() Config {
	gamePath := `C:\Program Files (x86)\Steam\steamapps\common\Skyrim Special Edition`
	cfg := Config{
		GamePath:      gamePath,
		ActiveProfile: "default",
		// ModsDir is filled by LoadConfig from the instance (s.ModsDir()) when
		// empty, so the default lands inside the instance.
	}
	if skse := filepath.Join(gamePath, "skse64_loader.exe"); fileExists(skse) {
		cfg.SkseExe = skse
	}
	return cfg
}

// LoadProfile reads a profile from its MO2 directory, falling back to a legacy
// JSON profile (pre-instance builds) — which is rewritten in MO2 format on the
// next save. Returns an empty profile with that id if neither exists.
func (s *Store) LoadProfile(id string) Profile {
	if p, ok := readProfileMO2(s.ProfileDir(id), id); ok {
		return p
	}
	// Legacy fallback: <.sml>\profiles\<id>.json.
	p := Profile{ID: id, Name: defaultName(id)}
	if data, err := os.ReadFile(s.profilePath(id)); err == nil {
		_ = json.Unmarshal(data, &p)
		p.ID = id
	}
	return p
}

func (s *Store) SaveProfile(p Profile) error {
	if p.ID == "" {
		return fmt.Errorf("profile id is empty")
	}
	return writeProfileMO2(s.ProfileDir(p.ID), p)
}

func (s *Store) DeleteProfile(id string) error {
	_ = os.Remove(s.profilePath(id)) // drop any legacy JSON too
	return os.RemoveAll(s.ProfileDir(id))
}

// ListProfiles returns all profiles on disk (at least "default"), reading the
// MO2 profile dirs plus any not-yet-converted legacy JSON profiles.
func (s *Store) ListProfiles() []Profile {
	seen := map[string]bool{}
	var out []Profile

	// MO2 profile directories under <instance>\profiles.
	if entries, err := os.ReadDir(filepath.Join(s.instance, "profiles")); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			id := e.Name()
			if !fileExists(filepath.Join(s.ProfileDir(id), modlistName)) {
				continue
			}
			seen[id] = true
			out = append(out, s.LoadProfile(id))
		}
	}
	// Legacy JSON profiles not yet converted.
	if entries, err := os.ReadDir(filepath.Join(s.root, "profiles")); err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			id := strings.TrimSuffix(e.Name(), ".json")
			if seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, s.LoadProfile(id))
		}
	}

	if len(out) == 0 {
		out = append(out, Profile{ID: "default", Name: "Default"})
	}
	return out
}

// WriteInstanceManifest writes <instance>\ModOrganizer.ini so the instance is a
// real, openable MO2 instance. Called whenever the game path, mods dir, or
// active profile changes. gameName/gameEdition default sensibly when empty.
func (s *Store) WriteInstanceManifest(gamePath, modsDir, selectedProfile, gameName, gameEdition string) error {
	if strings.TrimSpace(gameName) == "" {
		gameName = "Skyrim Special Edition"
	}
	if strings.TrimSpace(gameEdition) == "" {
		gameEdition = "Steam"
	}
	if strings.TrimSpace(selectedProfile) == "" {
		selectedProfile = "Default"
	}
	if strings.TrimSpace(modsDir) == "" {
		modsDir = s.ModsDir()
	}
	esc := func(p string) string { return strings.ReplaceAll(p, `\`, `\\`) }
	var b strings.Builder
	b.WriteString("[General]\n")
	fmt.Fprintf(&b, "gameName=%s\n", gameName)
	fmt.Fprintf(&b, "selected_profile=%s\n", selectedProfile)
	fmt.Fprintf(&b, "gamePath=%s\n", esc(gamePath))
	fmt.Fprintf(&b, "game_edition=%s\n", gameEdition)
	fmt.Fprintf(&b, "mod_directory=%s\n", esc(modsDir))
	fmt.Fprintf(&b, "base_directory=%s\n", esc(s.instance))
	return os.WriteFile(filepath.Join(s.instance, "ModOrganizer.ini"), []byte(b.String()), 0o644)
}

var idSanitizer = regexp.MustCompile(`[^a-z0-9_\-]+`)

// ProfileIDFromName converts a display name to a filesystem-safe id.
func ProfileIDFromName(name string) string {
	id := idSanitizer.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), "_")
	return strings.Trim(id, "_")
}

// migrateLegacyAppState moves a pre-instance %APPDATA%\SkyrimModLoader store
// (config.json + profiles\inis\overwrite\packs\backgrounds) into the instance's
// .sml dir. It runs once: if .sml already has a config.json the instance is
// already set up and this is a no-op. The legacy mods folder is NOT touched here
// (it can be huge and lives at a config-recorded path); app startup consolidates
// it separately. Best-effort: failures are logged, never fatal.
func migrateLegacyAppState(smlRoot string) {
	legacy, err := legacyRoot()
	if err != nil {
		return
	}
	// Nothing to do if there's no legacy store, or the instance is already
	// populated, or the legacy store *is* this instance's .sml (env edge cases).
	if sameDir(legacy, smlRoot) {
		return
	}
	if !fileExists(filepath.Join(legacy, "config.json")) {
		return
	}
	if fileExists(filepath.Join(smlRoot, "config.json")) {
		return
	}
	for _, name := range []string{"config.json", "profiles", "inis", "overwrite", "packs", "backgrounds", "mods"} {
		src := filepath.Join(legacy, name)
		if !fileExists(src) {
			continue
		}
		dst := filepath.Join(smlRoot, name)
		_ = os.RemoveAll(dst) // .sml dirs were just created empty; replace wholesale
		if err := os.Rename(src, dst); err != nil {
			fmt.Fprintf(os.Stderr, "warning: migrate legacy %s into instance: %v\n", name, err)
		}
	}
}

func sameDir(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
