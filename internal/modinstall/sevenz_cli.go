package modinstall

// Native fast path: when the system 7-Zip (7z.exe) is available we shell out to
// it for listing and extraction. The pure-Go decoder (github.com/bodgit/sevenzip)
// is ~10× slower at LZMA, so this is the difference between a multi-minute SMIM
// install and a few seconds. When 7z.exe is absent, callers fall back to the
// pure-Go archive path, which behaves identically (just slower).

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/sys/windows/registry"
)

var (
	sevenZipOnce sync.Once
	sevenZipLoc  string
)

// sevenZipPath returns the path to a usable 7z.exe, or "" if none is found.
// The result is cached for the lifetime of the process.
func sevenZipPath() string {
	sevenZipOnce.Do(func() { sevenZipLoc = findSevenZip() })
	return sevenZipLoc
}

func findSevenZip() string {
	candidates := []string{
		`C:\Program Files\7-Zip\7z.exe`,
		`C:\Program Files (x86)\7-Zip\7z.exe`,
	}
	// The 7-Zip installer records its directory in HKLM\SOFTWARE\7-Zip\Path
	// (HKCU for a per-user install). Pick that up so non-default installs work.
	for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		k, err := registry.OpenKey(root, `SOFTWARE\7-Zip`, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		if dir, _, err := k.GetStringValue("Path"); err == nil && dir != "" {
			candidates = append(candidates, filepath.Join(dir, "7z.exe"))
		}
		k.Close()
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c
		}
	}
	for _, name := range []string{"7z.exe", "7z"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

// isArchiveFile reports whether path is a regular .zip/.7z file (not a folder).
// The native path only applies to real archive files; dropped folders keep using
// the directory engine directly.
func isArchiveFile(p string) bool {
	if fi, err := os.Stat(p); err != nil || fi.IsDir() {
		return false
	}
	return IsSupportedArchive(p)
}

// runSeven runs 7z.exe and captures stdout. 7-Zip exit codes: 0 = success,
// 1 = warning (e.g. a skipped file) — both are treated as success — and 2+ are
// fatal errors, surfaced with the captured stderr.
func runSeven(args ...string) ([]byte, error) {
	cmd := exec.Command(sevenZipPath(), args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() <= 1 {
			return out.Bytes(), nil
		}
		return out.Bytes(), fmt.Errorf("7z %v: %w: %s", args, err, strings.TrimSpace(errb.String()))
	}
	return out.Bytes(), nil
}

// sevenList returns the file entries (directories excluded) inside archive, with
// names normalized to forward slashes — the same shape as archive.names(). It
// uses `7z l -ba -slt`, which reads only the archive metadata (no decompress).
func sevenList(archivePath string) ([]string, error) {
	out, err := runSeven("l", "-ba", "-slt", archivePath)
	if err != nil {
		return nil, err
	}
	var (
		names   []string
		curPath string
		isDir   bool
	)
	flush := func() {
		if curPath != "" && !isDir {
			names = append(names, norm(curPath))
		}
		curPath, isDir = "", false
	}
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			flush() // blank line separates -slt entry blocks
		case strings.HasPrefix(line, "Path = "):
			curPath = strings.TrimPrefix(line, "Path = ")
		case strings.HasPrefix(line, "Attributes = "):
			isDir = strings.ContainsRune(strings.TrimPrefix(line, "Attributes = "), 'D')
		}
	}
	flush()
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return names, nil
}

// sevenCat extracts a single entry to memory via `7z e -so` (extract to stdout).
// Only the one named file is decompressed, so reading a FOMOD config out of a
// large solid archive is near-instant.
func sevenCat(archivePath, entry string) ([]byte, error) {
	return runSeven("e", "-so", archivePath, filepath.FromSlash(entry))
}

// sevenExtractFilesToMem extracts the named entries in a single `7z x` pass into
// a temp dir (preserving their archive paths), reads them back, then removes the
// temp dir. For a solid archive this decompresses the block once for the whole
// set — the whole point of batching, versus one `7z e -so` (and one full-block
// decompress) per entry. Entries that fail to read back are omitted.
//
// It refuses an empty entry list: `7z x` with no file args would extract the
// entire archive, which is exactly the runaway we must never trigger.
func sevenExtractFilesToMem(archivePath string, entries []string) (map[string][]byte, error) {
	if len(entries) == 0 {
		return nil, errors.New("no entries requested")
	}
	tmp, err := os.MkdirTemp("", tempExtractPrefix)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	// -bso0 -bsp0 silence the file-list and progress streams (we don't parse them).
	args := []string{"x", archivePath, "-o" + tmp, "-y", "-bso0", "-bsp0"}
	for _, e := range entries {
		args = append(args, filepath.FromSlash(e))
	}
	if _, err := runSeven(args...); err != nil {
		return nil, err
	}

	out := make(map[string][]byte, len(entries))
	for _, e := range entries {
		if data, rerr := os.ReadFile(filepath.Join(tmp, filepath.FromSlash(e))); rerr == nil {
			out[e] = data
		}
	}
	return out, nil
}

// sevenExtractAll natively extracts the whole archive into dst (created if
// needed), emitting per-file extract progress. It uses `7z x … -bb1 -bsp0`,
// which logs one line per extracted entry ("- relative\path"); directory lines
// end in a separator and are skipped.
func sevenExtractAll(archivePath, dst string, prog ProgressFunc) error {
	total := 0
	if names, err := sevenList(archivePath); err == nil {
		total = len(names)
	}

	cmd := exec.Command(sevenZipPath(), "x", archivePath, "-o"+dst, "-y", "-bb1", "-bsp0")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if err := cmd.Start(); err != nil {
		return err
	}

	count := 0
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		name, ok := strings.CutPrefix(sc.Text(), "- ")
		if !ok {
			continue
		}
		if strings.HasSuffix(name, "\\") || strings.HasSuffix(name, "/") {
			continue // directory entry
		}
		count++
		cur := count
		if total > 0 && cur > total {
			cur = total
		}
		prog.emit(Progress{Phase: "extract", Message: norm(name), Current: cur, Total: total})
	}

	if err := cmd.Wait(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() <= 1 {
			return nil
		}
		return fmt.Errorf("7z extract: %w: %s", err, strings.TrimSpace(errb.String()))
	}
	return nil
}
