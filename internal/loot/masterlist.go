package loot

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// masterlistBranch is the LOOT metadata-syntax branch to pull rules from. It must
// match the vendored libloot's supported syntax version (libloot 0.29 → v0.29).
// Bump this together with vfs/third_party/libloot when upgrading libloot.
const masterlistBranch = "v0.29"

const (
	masterlistURL = "https://raw.githubusercontent.com/loot/skyrimse/" + masterlistBranch + "/masterlist.yaml"
	preludeURL    = "https://raw.githubusercontent.com/loot/prelude/" + masterlistBranch + "/prelude.yaml"
)

// Lists holds on-disk paths to the masterlist and its prelude. Either may be ""
// if unavailable (sorting then falls back to header-only ordering).
type Lists struct {
	Masterlist string
	Prelude    string
}

// EnsureMasterlist makes sure the masterlist + prelude exist under dir, fetching
// fresh copies when missing or older than maxAge. Network failures are tolerated:
// if a cached copy exists it's reused (sorting works offline with stale rules),
// and only a total absence (no cache, no network) yields a non-nil error.
func EnsureMasterlist(ctx context.Context, dir string, maxAge time.Duration) (Lists, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Lists{}, err
	}
	masterlist := filepath.Join(dir, "masterlist.yaml")
	prelude := filepath.Join(dir, "prelude.yaml")

	mlErr := refresh(ctx, masterlistURL, masterlist, maxAge)
	plErr := refresh(ctx, preludeURL, prelude, maxAge)

	out := Lists{}
	if fileExists(masterlist) {
		out.Masterlist = masterlist
		if fileExists(prelude) {
			out.Prelude = prelude
		}
	}
	if out.Masterlist == "" {
		if mlErr != nil {
			return out, fmt.Errorf("download masterlist: %w", mlErr)
		}
		if plErr != nil {
			return out, fmt.Errorf("download prelude: %w", plErr)
		}
	}
	return out, nil
}

// refresh downloads url to dst if dst is missing or older than maxAge. A failed
// download with an existing dst is not an error (the stale copy is kept).
func refresh(ctx context.Context, url, dst string, maxAge time.Duration) error {
	if fi, err := os.Stat(dst); err == nil && time.Since(fi.ModTime()) < maxAge {
		return nil // fresh enough
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "skyrim-mod-loader")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}

	tmp := dst + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
