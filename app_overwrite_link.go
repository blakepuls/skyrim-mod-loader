package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"syscall"

	"skyrim-mod-loader/internal/vfs"
)

// generatorOutputNames maps a known generator tool kind to the canonical output
// subfolder the loader creates and configures it against. These tools produce a
// mod-like output tree and demand an output folder that's exclusively theirs.
// Edit-in-place tools (LOOT/xEdit/CK) aren't here — their writes go to the
// shared overwrite, not a dedicated folder.
var generatorOutputNames = map[string]string{
	"pgpatcher": "PGPatcher",
	"dyndolod":  "DynDOLOD",
	"texgen":    "TexGen",
	"bodyslide": "BodySlide",
	"fnis":      "FNIS",
	"nemesis":   "Nemesis",
	"pandora":   "Pandora",
}

// repointActiveOutput makes the stable "output-active" junction resolve to the
// active pack's generated-output area (GenDir) and pre-creates a subfolder for
// each registered generator tool. External tools configured to output under it
// (e.g. <link>\PGPatcher) then always write into the current pack, so generated
// assets stay per-pack isolated without the user re-pointing each tool on every
// switch. Best-effort: a failure just leaves the stable path briefly stale; the
// real per-pack dirs are never affected.
func (a *App) repointActiveOutput() {
	a.mu.Lock()
	st := a.store
	active := a.cfg.ActiveProfile
	var subs []string
	for _, t := range a.cfg.Tools {
		if n, ok := generatorOutputNames[t.Kind]; ok {
			subs = append(subs, n)
		}
	}
	a.mu.Unlock()
	if st == nil {
		return
	}
	if err := repointJunction(st.ActiveOutputLink(), st.GenDir(active)); err != nil {
		fmt.Fprintf(os.Stderr, "warning: could not repoint active-output link: %v\n", err)
	}
	// Pre-create each generator tool's output folder so the configured path
	// exists and is empty (which satisfies the tools' "output must be exclusively
	// mine" check). Empty subfolders aren't overlaid (activeGenOverlays skips
	// them) until a tool actually writes output.
	for _, n := range subs {
		_ = os.MkdirAll(filepath.Join(st.GenDir(active), n), 0o755)
	}
}

// activeGenOverlays returns the non-empty per-tool subfolders of a pack's GenDir,
// each a generated-output overlay to fold into the VFS. Sorted for deterministic
// priority and shared-memory layout.
func (a *App) activeGenOverlays(profileID string) []string {
	a.mu.Lock()
	st := a.store
	a.mu.Unlock()
	if st == nil {
		return nil
	}
	entries, err := os.ReadDir(st.GenDir(profileID))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		sub := filepath.Join(st.GenDir(profileID), e.Name())
		if countFiles(sub) > 0 {
			out = append(out, sub)
		}
	}
	sort.Strings(out)
	return out
}

// composeVfsInputs places generated tool-output overlays above every mod in the
// VFS: mod priorities are shifted up by the overlay count and each overlay takes
// one of the lowest (winning) values, so a generated PGPatcher/DynDOLOD mesh
// overrides the original it patched. Priorities stay non-negative (ModDirEntry
// stores them unsigned).
func composeVfsInputs(mods []vfs.ModInput, genPaths []string) []vfs.ModInput {
	k := len(genPaths)
	if k == 0 {
		return mods
	}
	out := make([]vfs.ModInput, 0, len(mods)+k)
	for _, m := range mods {
		m.Priority += k
		out = append(out, m)
	}
	for gi, p := range genPaths {
		out = append(out, vfs.ModInput{
			ID:       "gen:" + filepath.Base(p),
			Path:     p,
			Priority: gi, // 0..k-1, all below the shifted mods → overlays win
			Enabled:  true,
		})
	}
	return out
}

// repointJunction (re)creates a directory junction at link that points to
// target. A junction (not a symlink) is used deliberately: it needs neither
// elevation nor Developer Mode, so it works for an ordinary consumer install.
// The target is created if absent; any existing junction at link is replaced,
// and a real directory left there by an instance copy/relocate is discarded
// (it's only ever a stale copy of generated content, recoverable per-pack).
func repointJunction(link, target string) error {
	if err := os.MkdirAll(target, 0o755); err != nil {
		return fmt.Errorf("create target %q: %w", target, err)
	}
	if _, err := os.Lstat(link); err == nil {
		if isReparsePoint(link) {
			// Existing junction: RemoveDirectory drops only the reparse point,
			// leaving the target's contents intact. Never RemoveAll a junction —
			// that would delete through it into the real generated-output folder.
			if rmErr := os.Remove(link); rmErr != nil {
				return fmt.Errorf("remove existing junction %q: %w", link, rmErr)
			}
		} else if rmErr := os.RemoveAll(link); rmErr != nil {
			return fmt.Errorf("remove stale dir %q: %w", link, rmErr)
		}
	}
	// mklink /J creates a junction without elevation (unlike directory symlinks).
	// Args are auto-quoted by exec, so paths with spaces are safe; HideWindow
	// keeps the cmd console from flashing on every switch/launch.
	cmd := exec.Command("cmd", "/c", "mklink", "/J", link, target)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("mklink /J %q %q: %w: %s", link, target, err, out)
	}
	return nil
}

// isReparsePoint reports whether path is a reparse point (junction/symlink), so
// repointJunction can tell a junction it owns apart from a real directory.
func isReparsePoint(path string) bool {
	p, err := syscall.UTF16PtrFromString(filepath.Clean(path))
	if err != nil {
		return false
	}
	attrs, err := syscall.GetFileAttributes(p)
	if err != nil {
		return false
	}
	return attrs&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
}
