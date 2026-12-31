// Package tools models external Skyrim modding tools (LOOT, xEdit, DynDOLOD,
// BodySlide, …) that the loader can launch inside the VFS so they see the same
// merged Data tree and active load order the game does. It owns the Tool record
// and the auto-detection logic; persistence lives in the store config and the
// launch wiring lives in the app layer.
package tools

import (
	"os"
	"path/filepath"
	"strings"
)

// Tool is one launchable external tool.
type Tool struct {
	ID         string `json:"id"`         // stable, filesystem-safe identifier
	Name       string `json:"name"`       // display name
	Kind       string `json:"kind"`       // known-tool kind (see KnownTools); "" for custom
	Exe        string `json:"exe"`        // absolute path to the executable
	Args       string `json:"args"`       // extra command-line arguments (raw, caller-quoted)
	WorkingDir string `json:"workingDir"` // working dir override ("" = exe's folder)
	UseVfs     bool   `json:"useVfs"`     // launch inside the VFS (sees merged Data)
}

// KnownTool describes a recognized modding tool: how to find its executable and
// the defaults to apply when we auto-detect one.
type KnownTool struct {
	Kind    string   // stable kind id
	Name    string   // display name
	ExeNames []string // candidate executable filenames (matched case-insensitively)
	Args    string   // default arguments
	UseVfs  bool     // whether it should run inside the VFS by default
	// SubDirs are folder-name fragments that commonly contain this tool, used to
	// narrow the recursive search (e.g. "DynDOLOD", "LOOT"). Empty matches anywhere.
	SubDirs []string
}

// KnownTools is the catalog of tools we can auto-detect. Order is the order
// detected tools are returned in.
//
// Almost every tool here should run inside the VFS: that's the whole point of a
// virtual file system — LOOT sorts the virtual plugin set, xEdit/DynDOLOD read
// the merged meshes/textures, BodySlide/FNIS/Nemesis read the combined assets.
// The Creation Kit is the notable case where users sometimes want the raw game
// folder, but it still benefits from seeing managed masters, so it defaults on.
var KnownTools = []KnownTool{
	{Kind: "loot", Name: "LOOT", ExeNames: []string{"LOOT.exe"}, UseVfs: true, SubDirs: []string{"LOOT"}},
	// Newer unified xEdit ships per-game binaries (xTESEdit* for TES games) instead
	// of the old game-named copies (SSEEdit*). 64-bit listed first. "-sse" selects
	// the Skyrim SE game mode so the unified binary skips its game-picker dialog
	// (harmless/redundant for the legacy SSEEdit.exe, which is already SSE-only).
	{Kind: "xedit", Name: "SSEEdit (xEdit)", ExeNames: []string{"xTESEdit64.exe", "SSEEdit64.exe", "xEdit64.exe", "xTESEdit.exe", "SSEEdit.exe", "xEdit.exe"}, Args: "-sse", UseVfs: true, SubDirs: []string{"SSEEdit", "xEdit", "Edit Scripts"}},
	{Kind: "dyndolod", Name: "DynDOLOD", ExeNames: []string{"DynDOLODx64.exe", "DynDOLOD.exe"}, UseVfs: true, SubDirs: []string{"DynDOLOD"}},
	{Kind: "pgpatcher", Name: "PGPatcher (ParallaxGen)", ExeNames: []string{"PGPatcher.exe", "ParallaxGen.exe"}, UseVfs: true, SubDirs: []string{"PGPatcher", "ParallaxGen"}},
	{Kind: "texgen", Name: "TexGen", ExeNames: []string{"TexGenx64.exe", "TexGen.exe"}, UseVfs: true, SubDirs: []string{"DynDOLOD"}},
	{Kind: "bodyslide", Name: "BodySlide", ExeNames: []string{"BodySlide x64.exe", "BodySlide.exe", "BodySlide x86.exe"}, UseVfs: true, SubDirs: []string{"CalienteTools", "BodySlide"}},
	{Kind: "outfitstudio", Name: "Outfit Studio", ExeNames: []string{"OutfitStudio x64.exe", "OutfitStudio.exe"}, UseVfs: true, SubDirs: []string{"CalienteTools", "BodySlide"}},
	{Kind: "fnis", Name: "FNIS", ExeNames: []string{"GenerateFNISforUsers.exe"}, UseVfs: true, SubDirs: []string{"FNIS Behavior", "tools", "GenerateFNIS_for_Users"}},
	{Kind: "nemesis", Name: "Nemesis", ExeNames: []string{"Nemesis Unlimited Behavior Engine.exe"}, UseVfs: true, SubDirs: []string{"Nemesis_Engine"}},
	{Kind: "pandora", Name: "Pandora Behaviour Engine+", ExeNames: []string{"Pandora Behaviour Engine+.exe", "Pandora Behaviour Engine.exe"}, UseVfs: true, SubDirs: []string{"Pandora"}},
	{Kind: "wryebash", Name: "Wrye Bash", ExeNames: []string{"Wrye Bash.exe"}, UseVfs: true, SubDirs: []string{"Wrye Bash", "Mopy"}},
	{Kind: "cao", Name: "Cathedral Assets Optimizer", ExeNames: []string{"CathedralAssetsOptimizer.exe"}, UseVfs: false, SubDirs: []string{"Cathedral", "CAO"}},
	{Kind: "bethini", Name: "BethINI", ExeNames: []string{"BethINI.exe", "BethINI Standalone.exe"}, UseVfs: false, SubDirs: []string{"BethINI"}},
	{Kind: "creationkit", Name: "Creation Kit", ExeNames: []string{"CreationKit.exe"}, UseVfs: true, SubDirs: nil},
	{Kind: "paradise", Name: "Paradise Halls / zEdit", ExeNames: []string{"zEdit.exe"}, UseVfs: true, SubDirs: []string{"zEdit"}},
}

// xeditGameModeFlags are the xEdit command-line switches that select a game
// mode. The unified xEdit binaries (xTESEdit/xFOEdit/xSFEdit) show a game picker
// unless one is supplied.
var xeditGameModeFlags = []string{
	"-sse", "-tes5vr", "-tes5", "-tes4", "-tes3",
	"-enderalse", "-enderal",
	"-fo4vr", "-fo4", "-fo3", "-fnv", "-sf1",
}

// EnsureXEditGameMode returns args guaranteed to carry an xEdit game-mode switch
// for xedit-kind tools, defaulting to -sse (this is a Skyrim SE loader). Args
// that already name a game mode are returned unchanged, so a user who set, say,
// -tes5vr is respected. Non-xedit tools pass through untouched. This heals older
// tool records saved with empty args before -sse became the detection default.
func EnsureXEditGameMode(kind, args string) string {
	if kind != "xedit" {
		return args
	}
	padded := " " + strings.ToLower(args) + " "
	for _, f := range xeditGameModeFlags {
		if strings.Contains(padded, " "+f+" ") {
			return args
		}
	}
	if strings.TrimSpace(args) == "" {
		return "-sse"
	}
	return "-sse " + args
}

// knownByExe indexes KnownTools by lowercased executable filename for quick
// classification of a hand-picked exe.
func knownByExe() map[string]KnownTool {
	m := map[string]KnownTool{}
	for _, kt := range KnownTools {
		for _, name := range kt.ExeNames {
			m[strings.ToLower(name)] = kt
		}
	}
	return m
}

// Classify returns the KnownTool matching an executable path by filename, if any.
func Classify(exe string) (KnownTool, bool) {
	kt, ok := knownByExe()[strings.ToLower(filepath.Base(exe))]
	return kt, ok
}

// Detect scans likely locations for known tools and returns one Tool per
// distinct executable found. searchRoots are extra directories to walk (the
// game folder, the mods dir, the loader's own Tools folder, …). Detection is
// best-effort: unreadable directories are skipped, and the search depth is
// bounded so a huge mods folder doesn't stall startup.
func Detect(searchRoots ...string) []Tool {
	wanted := knownByExe()
	seen := map[string]bool{}  // lowercased abs exe path -> found
	var out []Tool

	collect := func(path, name string) {
		kt, ok := wanted[strings.ToLower(name)]
		if !ok {
			return
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			abs = path
		}
		key := strings.ToLower(abs)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, Tool{
			ID:     kt.Kind,
			Name:   kt.Name,
			Kind:   kt.Kind,
			Exe:    abs,
			Args:   kt.Args,
			UseVfs: kt.UseVfs,
		})
	}

	// Explicit roots (game folder, mods dir, our tools folder) are walked deep —
	// mods nest tools several levels down. The standard install locations
	// (Program Files, LocalAppData) are enormous, so we only skim the top few
	// levels where standalone installers like LOOT and Wrye Bash actually live.
	for _, root := range dedupeExisting(searchRoots) {
		walkBounded(root, 6, collect)
	}
	for _, root := range dedupeExisting(standardRoots()) {
		walkBounded(root, 2, collect)
	}
	return out
}

// standardRoots are common install locations for standalone tools (LOOT, Wrye
// Bash, BethINI are frequently installed outside the game/mods folders).
func standardRoots() []string {
	var roots []string
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA"} {
		if v := os.Getenv(env); v != "" {
			roots = append(roots, v)
		}
	}
	return roots
}

func dedupeExisting(paths []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		clean := filepath.Clean(p)
		key := strings.ToLower(clean)
		if seen[key] {
			continue
		}
		if fi, err := os.Stat(clean); err != nil || !fi.IsDir() {
			continue
		}
		seen[key] = true
		out = append(out, clean)
	}
	return out
}

// walkBounded walks dir up to maxDepth levels deep, calling fn for every file
// (not directory). It deliberately skips obviously irrelevant trees to keep the
// scan fast on large mod collections.
func walkBounded(dir string, maxDepth int, fn func(path, name string)) {
	if maxDepth < 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		full := filepath.Join(dir, name)
		if e.IsDir() {
			if skipDir(name) {
				continue
			}
			walkBounded(full, maxDepth-1, fn)
			continue
		}
		if strings.HasSuffix(strings.ToLower(name), ".exe") {
			fn(full, name)
		}
	}
}

// skipDir prunes directories that never contain modding tools, sparing the
// scan from descending into asset-heavy trees.
func skipDir(name string) bool {
	switch strings.ToLower(name) {
	case "meshes", "textures", "sound", "music", "scripts", "interface",
		"seq", "strings", "video", "node_modules", ".git", "__pycache__",
		"facegeom", "facetint", "voices", "actors", "lodgen":
		return true
	}
	return false
}
