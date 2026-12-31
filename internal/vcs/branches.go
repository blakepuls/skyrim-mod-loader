package vcs

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// DefaultBranch is the branch created for a repo's first commit.
const DefaultBranch = "main"

// BranchInfo describes one branch for the UI.
type BranchInfo struct {
	Name    string `json:"name"`
	Hash    string `json:"hash"`
	Current bool   `json:"current"`
}

// The HEAD file holds one of:
//
//	"ref: <branch>"   attached to a branch (commits advance that branch)
//	"<64-hex hash>"   detached at a specific commit
//	""                empty repo (no commits yet)
const headRefPrefix = "ref: "

func (r *Repo) headFilePath() string       { return filepath.Join(r.dir, "refs", "HEAD") }
func (r *Repo) branchPath(n string) string { return filepath.Join(r.dir, "refs", "heads", n) }

func (r *Repo) readHEAD() string {
	data, err := os.ReadFile(r.headFilePath())
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// Head returns the commit hash HEAD resolves to, or "" if the repo has no commits.
func (r *Repo) Head() string {
	raw := r.readHEAD()
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, headRefPrefix) {
		return r.branchHash(strings.TrimPrefix(raw, headRefPrefix))
	}
	return raw // detached
}

// CurrentBranch returns the branch HEAD is attached to, or "" when detached.
func (r *Repo) CurrentBranch() string {
	raw := r.readHEAD()
	if strings.HasPrefix(raw, headRefPrefix) {
		return strings.TrimPrefix(raw, headRefPrefix)
	}
	return ""
}

// Detached reports whether HEAD points directly at a commit (not a branch) — a
// state where commits would be lost, so the UI prompts to create a branch.
func (r *Repo) Detached() bool {
	raw := r.readHEAD()
	return raw != "" && !strings.HasPrefix(raw, headRefPrefix)
}

func (r *Repo) branchHash(name string) string {
	data, err := os.ReadFile(r.branchPath(name))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func (r *Repo) setBranch(name, hash string) error {
	return writeAtomic(r.branchPath(name), []byte(hash), 0o644)
}

func (r *Repo) setHEADToBranch(name string) error {
	return writeAtomic(r.headFilePath(), []byte(headRefPrefix+name), 0o644)
}

func (r *Repo) setHEADDetached(hash string) error {
	return writeAtomic(r.headFilePath(), []byte(hash), 0o644)
}

// branchNames returns every branch name on disk, sorted.
func (r *Repo) branchNames() []string {
	entries, err := os.ReadDir(filepath.Join(r.dir, "refs", "heads"))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// Branches lists all branches with their tip hashes and which one is current. The
// current branch is always included even if it's "unborn" (HEAD points at it but it
// has no commit yet — a fresh repo on `main`), so the UI always shows where you are.
func (r *Repo) Branches() []BranchInfo {
	cur := r.CurrentBranch()
	seen := map[string]bool{}
	out := make([]BranchInfo, 0)
	for _, n := range r.branchNames() {
		seen[n] = true
		out = append(out, BranchInfo{Name: n, Hash: r.branchHash(n), Current: n == cur})
	}
	if cur != "" && !seen[cur] {
		out = append(out, BranchInfo{Name: cur, Hash: "", Current: true})
		sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	}
	return out
}

// ensureHEAD puts a brand-new repo on the default branch (unborn — no commit yet),
// so `main` is shown from the start and the first commit lands on it.
func (r *Repo) ensureHEAD() {
	if r.readHEAD() == "" {
		_ = r.setHEADToBranch(DefaultBranch)
	}
}

var branchNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._\-/]*$`)

// validBranchName guards against names that would escape refs/heads or confuse the
// HEAD format.
func validBranchName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("branch name is empty")
	}
	if !branchNameRe.MatchString(name) || strings.Contains(name, "..") {
		return fmt.Errorf("invalid branch name %q", name)
	}
	return nil
}

// CreateBranch makes a new branch at the current HEAD commit and switches to it
// (like `git checkout -b`). The working tree is unchanged — only HEAD moves.
func (r *Repo) CreateBranch(name string) error {
	if err := validBranchName(name); err != nil {
		return err
	}
	h := r.Head()
	if h == "" {
		return fmt.Errorf("cannot branch: the pack has no checkpoints yet")
	}
	if r.branchHash(name) != "" {
		return fmt.Errorf("branch %q already exists", name)
	}
	if err := r.setBranch(name, h); err != nil {
		return err
	}
	return r.setHEADToBranch(name)
}

// CreateBranchAt makes a new branch at the commit named by ref and switches to it (like
// `git checkout -b name ref`). Only HEAD moves here; the caller materializes the working
// tree by checking out the new branch. This lets the UI "branch from an old commit"
// without the detached-HEAD round-trip a plain checkout would cause.
func (r *Repo) CreateBranchAt(name, ref string) error {
	if err := validBranchName(name); err != nil {
		return err
	}
	h := r.Resolve(ref)
	if h == "" {
		return fmt.Errorf("unknown branch or commit %q", ref)
	}
	if r.branchHash(name) != "" {
		return fmt.Errorf("branch %q already exists", name)
	}
	if err := r.setBranch(name, h); err != nil {
		return err
	}
	return r.setHEADToBranch(name)
}

// DeleteBranch removes a branch (not the current one, and not the last one).
func (r *Repo) DeleteBranch(name string) error {
	if name == r.CurrentBranch() {
		return fmt.Errorf("cannot delete the current branch")
	}
	if len(r.branchNames()) <= 1 {
		return fmt.Errorf("cannot delete the last branch")
	}
	err := os.Remove(r.branchPath(name))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// migrateLegacyHEAD upgrades a pre-branches repo (HEAD held a raw hash and there
// were no branches) onto DefaultBranch, so existing packs keep their history.
func (r *Repo) migrateLegacyHEAD() {
	raw := r.readHEAD()
	if raw == "" || strings.HasPrefix(raw, headRefPrefix) {
		return
	}
	if len(r.branchNames()) > 0 {
		return // already has branches → the raw hash is a deliberate detached HEAD
	}
	if isHex64(raw) {
		_ = r.setBranch(DefaultBranch, raw)
		_ = r.setHEADToBranch(DefaultBranch)
	}
}

var hex64Re = regexp.MustCompile(`^[0-9a-f]{64}$`)

func isHex64(s string) bool { return hex64Re.MatchString(s) }

// Resolve turns a ref (branch name or commit hash) into a commit hash, or "" if it
// names neither.
func (r *Repo) Resolve(ref string) string {
	if h := r.branchHash(ref); h != "" {
		return h
	}
	if r.isCommit(ref) {
		return ref
	}
	return ""
}

// isCommit reports whether hash names an existing commit object.
func (r *Repo) isCommit(hash string) bool {
	if !isHex64(hash) {
		return false
	}
	_, err := os.Stat(r.commitPath(hash))
	return err == nil
}
