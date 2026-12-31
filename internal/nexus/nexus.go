// Package nexus is a thin client for the Nexus Mods public API (api.nexusmods.com)
// plus helpers for the nxm:// "Mod Manager Download" protocol. It covers exactly
// what the loader needs: validating the user's API key, reading mod/file
// metadata, resolving a download link (including the nxm key/expires form so
// non-premium accounts can download), md5 provenance backfill, and following the
// file-update graph to detect newer versions.
package nexus

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const apiBase = "https://api.nexusmods.com/v1"

// Client talks to the Nexus API with a personal API key.
type Client struct {
	apiKey string
	http   *http.Client
}

// New returns a client using the given personal API key (from the user's Nexus
// account page → API Access → "Personal API Key").
func New(apiKey string) *Client {
	return &Client{
		apiKey: strings.TrimSpace(apiKey),
		http:   &http.Client{Timeout: 60 * time.Second},
	}
}

// HasKey reports whether an API key is configured.
func (c *Client) HasKey() bool { return c.apiKey != "" }

func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	if c.apiKey == "" {
		return fmt.Errorf("no Nexus API key set (paste one in Settings)")
	}
	u := apiBase + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("apikey", c.apiKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Application-Name", "SkyrimModLoader")
	req.Header.Set("Application-Version", "0.1.0")

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		return fmt.Errorf("Nexus rejected the API key (401) — check it in Settings")
	}
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("not found on Nexus (404)")
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("Nexus API %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// ValidateResult is the response from /users/validate.json.
type ValidateResult struct {
	UserID    int    `json:"user_id"`
	Name      string `json:"name"`
	IsPremium bool   `json:"is_premium"`
	Email     string `json:"email"`
}

// Validate confirms the API key works and returns the account info.
func (c *Client) Validate(ctx context.Context) (ValidateResult, error) {
	var v ValidateResult
	err := c.get(ctx, "/users/validate.json", nil, &v)
	return v, err
}

// ModInfo is the subset of /games/{domain}/mods/{id}.json the loader stores.
type ModInfo struct {
	ModID      int    `json:"mod_id"`
	Name       string `json:"name"`
	Summary    string `json:"summary"`
	Version    string `json:"version"`
	Author     string `json:"author"`
	UploadedBy string `json:"uploaded_by"`
	CategoryID int    `json:"category_id"`
	Available  bool   `json:"available"`
	Status     string `json:"status"`
}

// Mod fetches a mod's metadata.
func (c *Client) Mod(ctx context.Context, domain string, modID int) (ModInfo, error) {
	var m ModInfo
	err := c.get(ctx, fmt.Sprintf("/games/%s/mods/%d.json", domain, modID), nil, &m)
	if m.ModID == 0 {
		m.ModID = modID
	}
	return m, err
}

// GameCategory is one entry from a game's category list (/games/{domain}.json).
type GameCategory struct {
	ID   int    `json:"category_id"`
	Name string `json:"name"`
}

type gameInfo struct {
	Categories []GameCategory `json:"categories"`
}

// Categories fetches a game's category list as an id->name map, used to turn the
// numeric category_id on a ModInfo into a human-readable name.
func (c *Client) Categories(ctx context.Context, domain string) (map[int]string, error) {
	var g gameInfo
	if err := c.get(ctx, fmt.Sprintf("/games/%s.json", domain), nil, &g); err != nil {
		return nil, err
	}
	out := make(map[int]string, len(g.Categories))
	for _, cat := range g.Categories {
		if cat.ID != 0 && cat.Name != "" {
			out[cat.ID] = cat.Name
		}
	}
	return out, nil
}

// FileInfo describes one downloadable file of a mod.
type FileInfo struct {
	FileID            int    `json:"file_id"`
	Name              string `json:"name"`
	Version           string `json:"version"`
	ModVersion        string `json:"mod_version"`
	CategoryID        int    `json:"category_id"`
	CategoryName      string `json:"category_name"` // MAIN | OPTIONAL | OLD_VERSION | …
	IsPrimary         bool   `json:"is_primary"`
	FileName          string `json:"file_name"`
	UploadedTimestamp int64  `json:"uploaded_timestamp"`
}

// FileUpdate is one edge in the old→new file-update graph.
type FileUpdate struct {
	OldFileID   int    `json:"old_file_id"`
	NewFileID   int    `json:"new_file_id"`
	OldFileName string `json:"old_file_name"`
	NewFileName string `json:"new_file_name"`
}

// FilesResult is /games/{domain}/mods/{id}/files.json.
type FilesResult struct {
	Files       []FileInfo   `json:"files"`
	FileUpdates []FileUpdate `json:"file_updates"`
}

// Files lists a mod's files and the update graph.
func (c *Client) Files(ctx context.Context, domain string, modID int) (FilesResult, error) {
	var f FilesResult
	err := c.get(ctx, fmt.Sprintf("/games/%s/mods/%d/files.json", domain, modID), nil, &f)
	return f, err
}

// LatestFile follows the file-update chain from currentFileID to its newest
// successor and returns that file's info. It reports ok=false when the current
// file has no recorded successor (i.e. it's already the latest, or unknown).
func (r FilesResult) LatestFile(currentFileID int) (FileInfo, bool) {
	next := make(map[int]int, len(r.FileUpdates))
	for _, u := range r.FileUpdates {
		next[u.OldFileID] = u.NewFileID
	}
	id := currentFileID
	seen := map[int]bool{id: true}
	moved := false
	for {
		n, ok := next[id]
		if !ok || seen[n] {
			break
		}
		seen[n] = true
		id = n
		moved = true
	}
	if !moved {
		return FileInfo{}, false
	}
	for _, f := range r.Files {
		if f.FileID == id {
			return f, true
		}
	}
	// Successor exists in the graph but isn't in the (non-archived) file list.
	return FileInfo{FileID: id}, true
}

// DownloadLink is one mirror entry from the download_link endpoint.
type DownloadLink struct {
	Name      string `json:"name"`
	ShortName string `json:"short_name"`
	URI       string `json:"URI"`
}

// DownloadLink resolves the CDN URL(s) for a file. For non-premium accounts the
// key+expires pair captured from the nxm:// link must be supplied; premium
// accounts can pass empty strings. The first entry is the recommended mirror.
func (c *Client) DownloadLink(ctx context.Context, domain string, modID, fileID int, key, expires string) ([]DownloadLink, error) {
	q := url.Values{}
	if key != "" {
		q.Set("key", key)
		q.Set("expires", expires)
	}
	var links []DownloadLink
	err := c.get(ctx, fmt.Sprintf("/games/%s/mods/%d/files/%d/download_link.json", domain, modID, fileID), q, &links)
	if err != nil {
		return nil, err
	}
	if len(links) == 0 {
		return nil, fmt.Errorf("Nexus returned no download mirrors (a free account needs the nxm:// download button)")
	}
	return links, nil
}

// Md5Result pairs a mod with the matched file for an md5 lookup.
type Md5Result struct {
	Mod  ModInfo  `json:"mod"`
	File FileInfo `json:"file_details"`
}

type md5Envelope struct {
	Mod         ModInfo  `json:"mod"`
	FileDetails FileInfo `json:"file_details"`
}

// Md5Search looks up a file by its MD5 to recover provenance for mods installed
// without it (md5 is lowercase hex of the original archive).
func (c *Client) Md5Search(ctx context.Context, domain, md5hex string) ([]Md5Result, error) {
	var env []md5Envelope
	err := c.get(ctx, fmt.Sprintf("/games/%s/mods/md5_search/%s.json", domain, strings.ToLower(md5hex)), nil, &env)
	if err != nil {
		return nil, err
	}
	out := make([]Md5Result, 0, len(env))
	for _, e := range env {
		out = append(out, Md5Result{Mod: e.Mod, File: e.FileDetails})
	}
	return out, nil
}

// NxmLink is a parsed nxm:// "Mod Manager Download" URL.
type NxmLink struct {
	Domain  string // game domain, e.g. "skyrimspecialedition"
	ModID   int
	FileID  int
	Key     string // short-lived download key (free accounts)
	Expires string // unix expiry paired with Key
	UserID  string
}

// ParseNXM parses nxm://<domain>/mods/<modId>/files/<fileId>?key=…&expires=…&user_id=…
func ParseNXM(raw string) (NxmLink, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return NxmLink{}, err
	}
	if !strings.EqualFold(u.Scheme, "nxm") {
		return NxmLink{}, fmt.Errorf("not an nxm:// link: %q", raw)
	}
	domain := u.Host
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	// expect: mods/<id>/files/<id>
	if len(parts) < 4 || parts[0] != "mods" || parts[2] != "files" {
		return NxmLink{}, fmt.Errorf("unexpected nxm path: %q", u.Path)
	}
	modID, err := strconv.Atoi(parts[1])
	if err != nil {
		return NxmLink{}, fmt.Errorf("bad mod id in nxm link: %v", err)
	}
	fileID, err := strconv.Atoi(parts[3])
	if err != nil {
		return NxmLink{}, fmt.Errorf("bad file id in nxm link: %v", err)
	}
	q := u.Query()
	return NxmLink{
		Domain:  domain,
		ModID:   modID,
		FileID:  fileID,
		Key:     q.Get("key"),
		Expires: q.Get("expires"),
		UserID:  q.Get("user_id"),
	}, nil
}

// ProgressFunc reports download progress; total is -1 when unknown.
type ProgressFunc func(done, total int64)

// Download streams url to dest, reporting progress. dest is written atomically
// (to dest+".part" then renamed).
func Download(ctx context.Context, url, dest string, prog ProgressFunc) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 0} // large files: no overall timeout
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed: %s", resp.Status)
	}

	tmp := dest + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	total := resp.ContentLength
	pw := &progressWriter{prog: prog, total: total}
	_, err = io.Copy(io.MultiWriter(f, pw), resp.Body)
	cerr := f.Close()
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if cerr != nil {
		os.Remove(tmp)
		return cerr
	}
	return os.Rename(tmp, dest)
}

type progressWriter struct {
	prog  ProgressFunc
	total int64
	done  int64
}

func (w *progressWriter) Write(p []byte) (int, error) {
	n := len(p)
	w.done += int64(n)
	if w.prog != nil {
		w.prog(w.done, w.total)
	}
	return n, nil
}
