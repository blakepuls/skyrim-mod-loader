package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Game settings editor — a curated, BethINI-style front end over Skyrim's INIs.
// The UI works in a friendly "value space" (bools are "1"/"0", window mode is an
// enum) and this layer maps each control to its real home across Skyrim.ini and
// SkyrimPrefs.ini, so callers never have to know which file or section a tweak
// lives in.

const (
	iniSkyrim = "Skyrim.ini"
	iniPrefs  = "SkyrimPrefs.ini"
)

// SettingOption is a single choice for an enum-typed setting.
type SettingOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// GameSetting is the DTO sent to the frontend: a control definition plus its
// current value resolved from disk (or the default when absent).
type GameSetting struct {
	ID      string          `json:"id"`
	Label   string          `json:"label"`
	Help    string          `json:"help,omitempty"`
	Group   string          `json:"group"`
	Type    string          `json:"type"` // bool | int | float | enum
	Value   string          `json:"value"`
	Default string          `json:"default"`
	Unit    string          `json:"unit,omitempty"`
	Options []SettingOption `json:"options,omitempty"`
	Min     *float64        `json:"min,omitempty"`
	Max     *float64        `json:"max,omitempty"`
}

// iniFiles holds the working copy of each INI we touch, so a batch of edits is
// applied in memory and only the files that actually changed get rewritten.
type iniFiles struct {
	skyrim string
	prefs  string
}

func (f *iniFiles) get(name string) string {
	if strings.EqualFold(name, iniPrefs) {
		return f.prefs
	}
	return f.skyrim
}

func (f *iniFiles) set(name, content string) {
	if strings.EqualFold(name, iniPrefs) {
		f.prefs = content
		return
	}
	f.skyrim = content
}

func loadIniFiles() iniFiles {
	read := func(name string) string {
		p := gameIniPath(name)
		if p == "" {
			return ""
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return ""
		}
		return string(data)
	}
	return iniFiles{skyrim: read(iniSkyrim), prefs: read(iniPrefs)}
}

type settingDef struct {
	id      string
	label   string
	help    string
	group   string
	typ     string
	def     string
	unit    string
	options []SettingOption
	min     *float64
	max     *float64

	read  func(f iniFiles) string
	write func(f *iniFiles, value string)
}

func f64(v float64) *float64 { return &v }

// simpleSetting maps one control to one INI key. For bools, onVal/offVal are the
// raw INI strings written for the "1"/"0" value-space (e.g. intro skip writes an
// empty sIntroSequence for on).
func simpleSetting(id, label, help, group, typ, file, section, key, def, unit, onVal, offVal string, min, max *float64, opts ...SettingOption) settingDef {
	return settingDef{
		id: id, label: label, help: help, group: group, typ: typ,
		def: def, unit: unit, options: opts, min: min, max: max,
		read: func(f iniFiles) string {
			v, present := getIniSectionEntry(f.get(file), section, key)
			if !present {
				return ""
			}
			if typ == "bool" {
				if strings.EqualFold(strings.TrimSpace(v), strings.TrimSpace(onVal)) {
					return "1"
				}
				return "0"
			}
			return strings.TrimSpace(v)
		},
		write: func(f *iniFiles, value string) {
			iniVal := value
			if typ == "bool" {
				if value == "1" {
					iniVal = onVal
				} else {
					iniVal = offVal
				}
			}
			f.set(file, setIniSectionValues(f.get(file), section, []iniValue{{Key: key, Value: iniVal}}))
		},
	}
}

func settingRegistry() []settingDef {
	return []settingDef{
		// --- Display ---
		simpleSetting("resWidth", "Resolution width", "", "Display", "int",
			iniPrefs, "Display", "iSize W", "1920", "px", "", "", f64(640), f64(7680)),
		simpleSetting("resHeight", "Resolution height", "", "Display", "int",
			iniPrefs, "Display", "iSize H", "1080", "px", "", "", f64(480), f64(4320)),
		windowModeSetting(),
		simpleSetting("vsync", "VSync", "Caps the framerate to your monitor's refresh rate. Off can cause physics issues above 60 FPS.", "Display", "bool",
			iniPrefs, "Display", "iPresentInterval", "1", "", "1", "0", nil, nil),
		simpleSetting("gamma", "Gamma", "Lower is brighter.", "Display", "float",
			iniPrefs, "Display", "fGamma", "1.0000", "", "", "", f64(0.4), f64(1.6)),
		fovSetting(),
		simpleSetting("anisotropy", "Anisotropic filtering", "Sharpens textures viewed at an angle.", "Display", "enum",
			iniPrefs, "Display", "iMaxAnisotropy", "1", "", "", "", nil, nil,
			SettingOption{Label: "Off", Value: "0"},
			SettingOption{Label: "2×", Value: "2"},
			SettingOption{Label: "4×", Value: "4"},
			SettingOption{Label: "8×", Value: "8"},
			SettingOption{Label: "16×", Value: "16"}),
		simpleSetting("shadowRes", "Shadow resolution", "Higher is sharper shadows at a performance cost.", "Display", "enum",
			iniPrefs, "Display", "iShadowMapResolution", "2048", "", "", "", nil, nil,
			SettingOption{Label: "1024", Value: "1024"},
			SettingOption{Label: "2048", Value: "2048"},
			SettingOption{Label: "4096", Value: "4096"}),
		simpleSetting("grassDensity", "Grass density", "Lower values pack grass denser. Vanilla is 20.", "Display", "int",
			iniSkyrim, "Grass", "iMinGrassSize", "20", "", "", "", f64(1), f64(120)),

		// --- Gameplay / fixes ---
		simpleSetting("introSkip", "Skip intro logos", "Skips the Bethesda intro videos on startup.", "Gameplay", "bool",
			iniSkyrim, "General", "sIntroSequence", "0", "", "", "BGS_Logo.bik", nil, nil),
		simpleSetting("mouseAccel", "Mouse acceleration", "Most players turn this off for a 1:1 mouse feel.", "Gameplay", "bool",
			iniSkyrim, "Controls", "bMouseAcceleration", "1", "", "1", "0", nil, nil),

		// --- Modding ---
		simpleSetting("looseFiles", "Load loose files (archive invalidation)", "Lets loose mod files override the base game. The loader sets this automatically on launch.", "Modding", "bool",
			iniSkyrim, "Archive", "bInvalidateOlderFiles", "0", "", "1", "0", nil, nil),
		simpleSetting("papyrusLog", "Papyrus script logging", "Writes script logs for debugging mods. Leave off for normal play — it costs performance.", "Modding", "bool",
			iniSkyrim, "Papyrus", "bEnableLogging", "0", "", "1", "0", nil, nil),
		simpleSetting("floatRenderTarget", "Floating-point render target", "Required by most ENB and reshade lighting setups.", "Modding", "bool",
			iniPrefs, "Display", "bFloatPointRenderTarget", "0", "", "1", "0", nil, nil),
	}
}

// windowModeSetting is a composite over bFull Screen + bBorderless in SkyrimPrefs.
func windowModeSetting() settingDef {
	const file, section = iniPrefs, "Display"
	return settingDef{
		id: "windowMode", label: "Window mode", group: "Display", typ: "enum",
		def: "fullscreen",
		options: []SettingOption{
			{Label: "Fullscreen", Value: "fullscreen"},
			{Label: "Windowed", Value: "windowed"},
			{Label: "Borderless", Value: "borderless"},
		},
		read: func(f iniFiles) string {
			fs, _ := getIniSectionEntry(f.get(file), section, "bFull Screen")
			bl, _ := getIniSectionEntry(f.get(file), section, "bBorderless")
			switch {
			case strings.TrimSpace(bl) == "1":
				return "borderless"
			case strings.TrimSpace(fs) == "1":
				return "fullscreen"
			case strings.TrimSpace(fs) == "0":
				return "windowed"
			}
			return ""
		},
		write: func(f *iniFiles, value string) {
			full, borderless := "1", "0"
			switch value {
			case "windowed":
				full, borderless = "0", "0"
			case "borderless":
				full, borderless = "0", "1"
			}
			f.set(file, setIniSectionValues(f.get(file), section, []iniValue{
				{Key: "bFull Screen", Value: full},
				{Key: "bBorderless", Value: borderless},
			}))
		},
	}
}

// fovSetting writes both world and first-person FOV together in Skyrim.ini.
func fovSetting() settingDef {
	const file, section = iniSkyrim, "Display"
	return settingDef{
		id: "fov", label: "Field of view", help: "Vanilla is 80. Higher feels wider but can distort up close.",
		group: "Display", typ: "int", def: "80", min: f64(60), max: f64(120),
		read: func(f iniFiles) string {
			v, _ := getIniSectionEntry(f.get(file), section, "fDefaultWorldFOV")
			return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), ".0000"))
		},
		write: func(f *iniFiles, value string) {
			f.set(file, setIniSectionValues(f.get(file), section, []iniValue{
				{Key: "fDefaultWorldFOV", Value: value},
				{Key: "fDefault1stPersonFOV", Value: value},
			}))
		},
	}
}

// GameIniFiles carries the raw text of the two INIs across the boundary so the
// frontend can edit them directly while the quick controls stay in sync — both
// sides are just views over this same text.
type GameIniFiles struct {
	Skyrim string `json:"skyrim"`
	Prefs  string `json:"prefs"`
}

func (f GameIniFiles) toIni() iniFiles { return iniFiles{skyrim: f.Skyrim, prefs: f.Prefs} }
func fromIni(f iniFiles) GameIniFiles  { return GameIniFiles{Skyrim: f.skyrim, Prefs: f.prefs} }

// readSettings resolves every registered control's current value from the given
// file text, falling back to the documented default when a key isn't present.
func readSettings(files iniFiles) []GameSetting {
	defs := settingRegistry()
	out := make([]GameSetting, 0, len(defs))
	for _, d := range defs {
		val := d.read(files)
		if val == "" {
			val = d.def
		}
		out = append(out, GameSetting{
			ID: d.id, Label: d.label, Help: d.help, Group: d.group,
			Type: d.typ, Value: val, Default: d.def, Unit: d.unit,
			Options: d.options, Min: d.min, Max: d.max,
		})
	}
	return out
}

// GetGameIniFiles loads the raw text of both INIs for the ACTIVE pack (its own
// stored copy, falling back to the default baseline, then live Documents).
func (a *App) GetGameIniFiles() GameIniFiles {
	a.mu.Lock()
	id := a.cfg.ActiveProfile
	a.mu.Unlock()
	return fromIni(a.packIniSeeded(id))
}

// ReadGameSettings parses the quick-control values out of the provided file text
// (not disk), so the UI can refresh the controls after a raw edit.
func (a *App) ReadGameSettings(files GameIniFiles) []GameSetting {
	return readSettings(files.toIni())
}

// ApplyGameSettings writes a batch of value-space changes into the provided file
// text and returns the updated text — no disk access, so a control change can
// update the embedded editor live.
func (a *App) ApplyGameSettings(files GameIniFiles, values map[string]string) GameIniFiles {
	f := files.toIni()
	defByID := map[string]settingDef{}
	for _, d := range settingRegistry() {
		defByID[d.id] = d
	}
	for id, val := range values {
		if d, ok := defByID[id]; ok {
			d.write(&f, val)
		}
	}
	return fromIni(f)
}

// SaveGameIniFiles persists the edited text into the ACTIVE pack's store. If
// that pack's INIs are currently deployed (the game's Documents folder still
// holds this pack's copy, i.e. we've launched/switched this session), the edits
// are also pushed live so a running launcher picks them up. Otherwise Documents
// is left untouched and the pack's INI is deployed on its next launch/switch.
func (a *App) SaveGameIniFiles(files GameIniFiles) error {
	a.mu.Lock()
	id := a.cfg.ActiveProfile
	a.mu.Unlock()

	if err := a.savePackIni(id, files.toIni()); err != nil {
		return err
	}

	// Push live only if we've already deployed a pack INI at least once (the
	// .pre-loader.bak of the user's original exists). Until then Documents holds
	// the user's pristine vanilla INI and we don't clobber it for a mere edit.
	if iniEverDeployed() {
		a.deployPackIni(id)
	}
	return nil
}

func writeGameIni(name, content string) error {
	path := gameIniPath(name)
	if path == "" {
		return fmt.Errorf("could not locate where %s should live", name)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if existing, err := os.ReadFile(path); err == nil && len(existing) > 0 {
		backup := path + ".pre-loader.bak"
		if _, statErr := os.Stat(backup); os.IsNotExist(statErr) {
			_ = os.WriteFile(backup, existing, 0o644)
		}
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

// getIniSectionEntry reports a key's raw value and whether it is present at all,
// so callers can tell "absent" (use default) apart from "present but empty"
// (e.g. an intentionally blank sIntroSequence).
func getIniSectionEntry(content, section, key string) (string, bool) {
	lines := splitIniLines(content)
	start, end := findIniSection(lines, section)
	if start == -1 {
		return "", false
	}
	for i := start + 1; i < end; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "#") {
			continue
		}
		eq := strings.Index(trimmed, "=")
		if eq < 0 {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(trimmed[:eq]), key) {
			return strings.TrimSpace(trimmed[eq+1:]), true
		}
	}
	return "", false
}
