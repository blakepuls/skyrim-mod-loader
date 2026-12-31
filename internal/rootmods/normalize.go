package rootmods

import (
	"os"
	"path/filepath"
	"strings"
)

// IsRootSignalDir reports whether name is a folder that must keep its name in the
// game root (e.g. "enbseries", "reshade-shaders"). Used so a preset dropped as
// one of these folders deploys to <GameRoot>/<name>/ instead of being flattened.
func IsRootSignalDir(name string) bool {
	return rootSignalDirs[strings.ToLower(name)]
}

// NormalizeDrop reorganizes a freshly-installed root item so it deploys to the
// correct game-root layout, fixing the two ways a mixed ENB/preset archive gets
// mangled by a naive "everything to the game root" copy:
//
//   - wholeIsData: the dropped item is itself a Data folder (e.g. the user
//     dragged "Data") — its contents are Data-relative, so the caller should
//     install it as a Data mod, not a root mod.
//   - dataDir: the item contains a top-level Data/ subfolder (e.g. NAT's
//     "INSTALL MAIN FILES FIRST" wrapper) — it's split off into a temp dir the
//     caller installs as a Data mod, then removes.
//
// It also re-nests a structural folder dropped on its own: if itemDir is named
// like "enbseries", its contents are moved under an "enbseries/" subfolder so
// they deploy to <GameRoot>/enbseries/... rather than flattened onto the root
// (which is what broke NAT's enbseries\W\ weather files).
//
// itemDir is mutated in place. The caller owns dataDir (move/install, then
// remove it).
func NormalizeDrop(itemDir string) (dataDir string, wholeIsData bool, err error) {
	base := filepath.Base(itemDir)
	if strings.EqualFold(base, "Data") {
		return "", true, nil
	}

	entries, err := os.ReadDir(itemDir)
	if err != nil {
		return "", false, err
	}

	// Split a top-level Data/ subfolder out for the caller to make a Data mod.
	for _, e := range entries {
		if e.IsDir() && strings.EqualFold(e.Name(), "Data") {
			d := itemDir + "__data"
			_ = os.RemoveAll(d)
			if rerr := os.Rename(filepath.Join(itemDir, e.Name()), d); rerr != nil {
				return "", false, rerr
			}
			dataDir = d
			break
		}
	}

	// A structural folder dropped on its own must keep its name in the game root.
	if IsRootSignalDir(base) {
		if nerr := nestUnder(itemDir, base); nerr != nil {
			return dataDir, false, nerr
		}
	}
	return dataDir, false, nil
}

// nestUnder moves everything currently in dir into a new subfolder dir/<name>,
// so dir ends up containing exactly one entry: the named folder.
func nestUnder(dir, name string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	tmp := dir + "__nest"
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	for _, e := range entries {
		if err := os.Rename(filepath.Join(dir, e.Name()), filepath.Join(tmp, e.Name())); err != nil {
			return err
		}
	}
	return os.Rename(tmp, filepath.Join(dir, name))
}
