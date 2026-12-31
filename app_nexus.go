package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"skyrim-mod-loader/internal/modinstall"
	"skyrim-mod-loader/internal/modmeta"
	"skyrim-mod-loader/internal/nexus"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// nexusGameDomain is the Nexus "game domain" this loader targets. nxm:// links
// carry their own domain (honored on download), but md5 backfill and update
// checks use this constant.
const nexusGameDomain = "skyrimspecialedition"

// nexusProvenance is the data resolved for a download in flight, stashed until
// the install pipeline finishes and recordInstallMeta can attach it.
type nexusProvenance struct {
	domain   string
	modID    int
	fileID   int
	version  string
	author   string
	category string
	name     string // mod-page title (shared by every file on the page)
	fileName string // this specific file's name (distinguishes files on one page)
}

// nexusClient builds a client from the configured API key.
func (a *App) nexusClient() *nexus.Client {
	a.mu.Lock()
	stored := a.cfg.NexusAPIKey
	a.mu.Unlock()
	return nexus.New(decryptNexusKey(stored))
}

func (a *App) putPendingNexus(archivePath string, prov nexusProvenance) {
	a.nexusMu.Lock()
	defer a.nexusMu.Unlock()
	if a.pendingNexus == nil {
		a.pendingNexus = map[string]nexusProvenance{}
	}
	a.pendingNexus[strings.ToLower(archivePath)] = prov
}

func (a *App) takePendingNexus(archivePath string) (nexusProvenance, bool) {
	a.nexusMu.Lock()
	defer a.nexusMu.Unlock()
	key := strings.ToLower(archivePath)
	prov, ok := a.pendingNexus[key]
	if ok {
		delete(a.pendingNexus, key)
	}
	return prov, ok
}

// categoryName resolves a Nexus numeric category id to its human name for a game
// domain, lazily fetching and caching the game's category list. Category is
// decorative (it drives the mods-list tag/filter), so any failure or unknown id
// yields "" rather than an error — it must never block an install.
func (a *App) categoryName(ctx context.Context, c *nexus.Client, domain string, catID int) string {
	if catID == 0 || c == nil {
		return ""
	}
	if domain == "" {
		domain = nexusGameDomain
	}
	a.nexusMu.Lock()
	cats, ok := a.nexusCats[domain]
	a.nexusMu.Unlock()
	if !ok {
		fetched, err := c.Categories(ctx, domain) // network I/O — outside the lock
		if err != nil {
			return ""
		}
		a.nexusMu.Lock()
		if a.nexusCats == nil {
			a.nexusCats = map[string]map[int]string{}
		}
		a.nexusCats[domain] = fetched
		cats = fetched
		a.nexusMu.Unlock()
	}
	return cats[catID]
}

// NexusStatus reports whether a usable API key is configured (for Settings).
type NexusStatus struct {
	HasKey    bool   `json:"hasKey"`
	Valid     bool   `json:"valid"`
	UserName  string `json:"userName,omitempty"`
	IsPremium bool   `json:"isPremium"`
	Error     string `json:"error,omitempty"`
}

// ValidateNexusKey checks the configured API key against Nexus and returns the
// account it belongs to. Used by the Settings "Verify" button.
func (a *App) ValidateNexusKey() NexusStatus {
	c := a.nexusClient()
	if !c.HasKey() {
		return NexusStatus{HasKey: false}
	}
	v, err := c.Validate(context.Background())
	if err != nil {
		return NexusStatus{HasKey: true, Error: err.Error()}
	}
	return NexusStatus{HasKey: true, Valid: true, UserName: v.Name, IsPremium: v.IsPremium}
}

// HandleNXM resolves an nxm:// "Mod Manager Download" link: it downloads the
// file, captures Nexus provenance, and hands the local archive to the normal
// install pipeline by emitting "nxm-install" (which the frontend processes
// exactly like a dropped file, including the FOMOD wizard). Runs async; status
// and errors are streamed as events.
func (a *App) HandleNXM(raw string) {
	go a.handleNXM(raw)
}

func (a *App) handleNXM(raw string) {
	link, err := nexus.ParseNXM(raw)
	if err != nil {
		a.emitNexusError(nil, fmt.Sprintf("Bad Nexus link: %v", err))
		return
	}
	logNXM("handle nxm parsed domain=%s mod=%d file=%d key=%t expires=%t", link.Domain, link.ModID, link.FileID, link.Key != "", link.Expires != "")
	c := a.nexusClient()
	if !c.HasKey() {
		a.emitNexusError(nil, "Set your Nexus API key in Settings to install with one click.")
		return
	}
	ctx := context.Background()

	links, err := c.DownloadLink(ctx, link.Domain, link.ModID, link.FileID, link.Key, link.Expires)
	if err != nil {
		a.emitNexusError(nil, fmt.Sprintf("Couldn't get a download link: %v", err))
		return
	}
	logNXM("download link resolved mirrors=%d domain=%s mod=%d file=%d", len(links), link.Domain, link.ModID, link.FileID)

	// Resolve metadata in parallel-ish (sequential is fine; these are small).
	mod, _ := c.Mod(ctx, link.Domain, link.ModID)
	file := a.resolveFileInfo(ctx, c, link)

	fileName := file.FileName
	if fileName == "" {
		fileName = fmt.Sprintf("nexus-%d-%d.archive", link.ModID, link.FileID)
	}
	dlDir := filepath.Join(os.TempDir(), "SkyrimModLoader-nxm")
	if err := os.MkdirAll(dlDir, 0o755); err != nil {
		a.emitNexusError(nil, fmt.Sprintf("Couldn't create download dir: %v", err))
		return
	}
	dest := filepath.Join(dlDir, sanitizeFileName(fileName))

	title := mod.Name
	if title == "" {
		title = fileName
	}
	job := a.startProgress(title)
	job.Set("download", "Downloading from Nexus…", 0, 0)

	var lastEmit time.Time
	progErr := nexus.Download(ctx, links[0].URI, dest, func(done, total int64) {
		now := time.Now()
		if now.Sub(lastEmit) < 60*time.Millisecond && !(total > 0 && done >= total) {
			return
		}
		lastEmit = now
		job.Set("download", downloadMessage(done, total), int(done>>10), int(total>>10)) // KiB, fits int
	})
	if progErr != nil {
		a.emitNexusError(job, fmt.Sprintf("Download failed: %v", progErr))
		return
	}
	logNXM("download complete dest=%q", dest)
	// The drop pipeline (triggered by nxm-install) opens its own progress row, so
	// retire this download row at the handoff.
	job.Clear()

	// Stash provenance so recordInstallMeta upgrades the install to Nexus.
	a.putPendingNexus(dest, nexusProvenance{
		domain:   link.Domain,
		modID:    link.ModID,
		fileID:   link.FileID,
		version:  firstNonEmpty(file.Version, file.ModVersion, mod.Version),
		author:   mod.Author,
		category: a.categoryName(ctx, c, link.Domain, mod.CategoryID),
		name:     mod.Name,
		fileName: file.Name,
	})

	// Hand off to the frontend's normal drop pipeline (handles FOMOD wizard).
	logNXM("emitting nxm-install dest=%q", dest)
	wailsruntime.EventsEmit(a.ctx, "nxm-install", dest)
}

// resolveFileInfo fetches the specific file's info (version, filename) from the
// mod's file list, falling back to a zero value if the list can't be read.
func (a *App) resolveFileInfo(ctx context.Context, c *nexus.Client, link nexus.NxmLink) nexus.FileInfo {
	files, err := c.Files(ctx, link.Domain, link.ModID)
	if err != nil {
		return nexus.FileInfo{}
	}
	for _, f := range files.Files {
		if f.FileID == link.FileID {
			return f
		}
	}
	return nexus.FileInfo{}
}

// CheckUpdates queries Nexus for every mod with Nexus provenance, records the
// latest file/version via the update graph, and returns how many updates are
// now available. Errors for individual mods are skipped (e.g. removed mods).
func (a *App) CheckUpdates() (int, error) {
	if a.meta == nil {
		return 0, fmt.Errorf("metadata store unavailable")
	}
	c := a.nexusClient()
	if !c.HasKey() {
		return 0, fmt.Errorf("set your Nexus API key in Settings first")
	}
	ctx := context.Background()
	all := a.meta.All()

	updates := 0
	for id, m := range all {
		if m.Source != modmeta.SourceNexus || m.ModID == 0 || m.FileID == 0 {
			continue
		}
		files, err := c.Files(ctx, domainOf(m), m.ModID)
		if err != nil {
			continue
		}
		m.CheckedAt = time.Now()
		// Backfill the category for mods installed before category tracking existed
		// (or without it). One extra call per uncategorized mod, only until filled.
		if m.Category == "" {
			if info, err := c.Mod(ctx, domainOf(m), m.ModID); err == nil {
				m.Category = a.categoryName(ctx, c, domainOf(m), info.CategoryID)
			}
		}
		if latest, ok := files.LatestFile(m.FileID); ok {
			m.LatestFileID = latest.FileID
			m.LatestVersion = firstNonEmpty(latest.Version, latest.ModVersion)
		} else {
			m.LatestFileID = m.FileID // up to date
			m.LatestVersion = ""
		}
		_ = a.meta.Save(m)
		if m.UpdateAvailable() {
			updates++
		}
		_ = id
	}
	return updates, nil
}

// BackfillMetadata identifies "local" mods by the MD5 of their original archive
// and upgrades them to full Nexus provenance. Returns how many were upgraded.
func (a *App) BackfillMetadata() (int, error) {
	if a.meta == nil {
		return 0, fmt.Errorf("metadata store unavailable")
	}
	c := a.nexusClient()
	if !c.HasKey() {
		return 0, fmt.Errorf("set your Nexus API key in Settings first")
	}
	ctx := context.Background()

	upgraded := 0
	for id, m := range a.meta.All() {
		if m.Source == modmeta.SourceNexus || m.ArchiveHash == nil || m.ArchiveHash.Value == "" {
			continue
		}
		results, err := c.Md5Search(ctx, nexusGameDomain, m.ArchiveHash.Value)
		if err != nil || len(results) == 0 {
			continue
		}
		r := results[0]
		m.Source = modmeta.SourceNexus
		m.GameDomain = nexusGameDomain
		m.ModID = r.Mod.ModID
		m.FileID = r.File.FileID
		m.Version = firstNonEmpty(r.File.Version, r.File.ModVersion, r.Mod.Version, m.Version)
		m.Author = firstNonEmpty(r.Mod.Author, m.Author)
		m.Category = firstNonEmpty(a.categoryName(ctx, c, m.GameDomain, r.Mod.CategoryID), m.Category)
		if r.Mod.Name != "" {
			m.Name = r.Mod.Name
		}
		m.UpdatedAt = time.Now()
		_ = a.meta.Save(m)
		upgraded++
		_ = id
	}
	return upgraded, nil
}

// UpdateMod downloads the latest known file for a mod and reinstalls it in place
// (replaying the recorded FOMOD selection), preserving the mod's id, priority
// and enabled state. Requires Nexus provenance with a known newer file.
func (a *App) UpdateMod(id string) error {
	if a.meta == nil {
		return fmt.Errorf("metadata store unavailable")
	}
	m, ok := a.meta.Load(id)
	if !ok || m.Source != modmeta.SourceNexus || m.ModID == 0 {
		return fmt.Errorf("%q has no Nexus provenance to update from", id)
	}
	target := m.LatestFileID
	if target == 0 || target == m.FileID {
		// Nothing known to update to; re-check first.
		return fmt.Errorf("no newer file known for %q — run Check for Updates", id)
	}
	return a.installNexusFileInPlace(m, target, true)
}

// ReinstallMod re-downloads the exact file a mod is currently on and reinstalls
// it in place (replaying the recorded FOMOD selection) — for repairing deleted
// or corrupted files, or redoing a botched FOMOD pick. Unlike UpdateMod it does
// not require a newer file, and it preserves any pending update flag. Requires
// Nexus provenance.
func (a *App) ReinstallMod(id string) error {
	if a.meta == nil {
		return fmt.Errorf("metadata store unavailable")
	}
	m, ok := a.meta.Load(id)
	if !ok || m.Source != modmeta.SourceNexus || m.ModID == 0 || m.FileID == 0 {
		return fmt.Errorf("%q has no Nexus provenance to reinstall from", id)
	}
	return a.installNexusFileInPlace(m, m.FileID, false)
}

// installNexusFileInPlace downloads targetFileID for mod m, installs it into the
// mods dir, then atomically swaps it into the existing mod folder so the id,
// priority and enabled state stay put. Provenance is repointed at the installed
// file. When resetUpdateTracking is true (an update) the pending-update flag is
// cleared; when false (a same-version reinstall) it is left intact so a known
// update still surfaces afterwards. Shared by UpdateMod and ReinstallMod.
func (a *App) installNexusFileInPlace(m modmeta.Meta, targetFileID int, resetUpdateTracking bool) error {
	c := a.nexusClient()
	if !c.HasKey() {
		return fmt.Errorf("set your Nexus API key in Settings first")
	}
	ctx := context.Background()

	a.mu.Lock()
	modsDir := a.cfg.ModsDir
	a.mu.Unlock()

	job := a.startProgress(m.Name)
	prog := job.Emit
	archivePath, target, err := a.downloadNexusFile(ctx, c, m, targetFileID, prog)
	if err != nil {
		job.Clear()
		return err
	}
	defer os.Remove(archivePath)

	if err := a.installArchiveInPlace(m.ID, modsDir, archivePath, len(m.FomodSelection) > 0, m.FomodSelection, prog); err != nil {
		job.Clear()
		return err
	}

	// Update provenance to the installed file.
	m.FileID = targetFileID
	if target.Version != "" || target.ModVersion != "" {
		m.Version = firstNonEmpty(target.Version, target.ModVersion, m.Version)
	} else if resetUpdateTracking && m.LatestVersion != "" {
		m.Version = m.LatestVersion
	}
	if resetUpdateTracking {
		m.LatestFileID = targetFileID
		m.LatestVersion = ""
	}
	m.UpdatedAt = time.Now()
	// The archive hash is recomputed cheaply from the downloaded file so the
	// record stays valid for export integrity / future md5 backfill.
	if h, sz, herr := modmeta.HashFileMD5(archivePath); herr == nil {
		m.ArchiveName = filepath.Base(archivePath)
		m.ArchiveHash = h
		m.ArchiveSize = sz
	}
	_ = a.meta.Save(m)

	prog(modinstall.Progress{Phase: "scan", Message: "Scanning mods folder…"})
	a.rescan()
	job.Done()
	return nil
}

// nxmTempDir is where re-downloaded Nexus archives are staged before being
// installed in place (reinstall / update / reconfigure).
func nxmTempDir() string { return filepath.Join(os.TempDir(), "SkyrimModLoader-nxm") }

// downloadNexusFile resolves a download link for fileID and downloads it into the
// nxm temp dir, returning the local archive path and the file's info. The caller
// owns deleting the file. download_link without an nxm key needs a Premium
// account; the error spells out the free-user fallback.
func (a *App) downloadNexusFile(ctx context.Context, c *nexus.Client, m modmeta.Meta, fileID int, prog modinstall.ProgressFunc) (string, nexus.FileInfo, error) {
	links, err := c.DownloadLink(ctx, domainOf(m), m.ModID, fileID, "", "")
	if err != nil {
		return "", nexus.FileInfo{}, fmt.Errorf("couldn't get a download link (free accounts must use the Nexus \"Mod Manager Download\" button): %w", err)
	}
	dlDir := nxmTempDir()
	_ = os.MkdirAll(dlDir, 0o755)
	files, _ := c.Files(ctx, domainOf(m), m.ModID)
	info := findFile(files, fileID)
	fileName := info.FileName
	if fileName == "" {
		fileName = fmt.Sprintf("nexus-%d-%d.archive", m.ModID, fileID)
	}
	archivePath := filepath.Join(dlDir, sanitizeFileName(fileName))
	dlErr := nexus.Download(ctx, links[0].URI, archivePath, func(done, total int64) {
		prog(modinstall.Progress{Phase: "download", Message: downloadMessage(done, total), Current: int(done >> 10), Total: int(total >> 10)})
	})
	if dlErr != nil {
		return "", info, fmt.Errorf("download failed: %w", dlErr)
	}
	return archivePath, info, nil
}

// installArchiveInPlace installs archivePath into modsDir (a FOMOD install with
// the given selection when fomod is true, else a simple extract) then atomically
// swaps the result into the existing mod folder <modsDir>/<id> so its priority
// and enabled state stay put. Whether the source is a FOMOD is passed explicitly
// rather than inferred from the selection, because a valid reconfigure can end
// up selecting nothing.
func (a *App) installArchiveInPlace(id, modsDir, archivePath string, fomod bool, selection []string, prog modinstall.ProgressFunc) error {
	var freshDir string
	var err error
	if fomod {
		freshDir, err = modinstall.InstallFomod(archivePath, modsDir, selection, prog)
	} else {
		freshDir, err = modinstall.InstallSimple(archivePath, modsDir, prog)
	}
	if err != nil {
		return fmt.Errorf("install failed: %w", err)
	}
	dest := filepath.Join(modsDir, id)
	if strings.EqualFold(freshDir, dest) {
		return nil
	}
	if err := os.RemoveAll(dest); err != nil {
		os.RemoveAll(freshDir)
		return fmt.Errorf("replace old files: %w", err)
	}
	if err := os.Rename(freshDir, dest); err != nil {
		return fmt.Errorf("swap in updated files: %w", err)
	}
	return nil
}

// ReconfigurePlan drives an in-place FOMOD reconfigure on the frontend: the temp
// archive to install from, its FOMOD options, and the mod's currently-recorded
// selection so the wizard can open pre-seeded with the existing choices.
type ReconfigurePlan struct {
	ArchivePath      string                  `json:"archivePath"`
	Fomod            *modinstall.FomodConfig `json:"fomod"`
	CurrentSelection []string                `json:"currentSelection"`
}

// BeginReconfigure re-downloads the exact file a mod is currently on and inspects
// it, returning its FOMOD options so the frontend can reopen the installer wizard
// pre-seeded with the recorded selection. The caller MUST finish the flow with
// ApplyReconfigure (which consumes the temp archive) or DiscardReconfigure (to
// clean it up on cancel). Errors if the mod has no Nexus provenance or its
// archive isn't a FOMOD installer.
func (a *App) BeginReconfigure(id string) (ReconfigurePlan, error) {
	if a.meta == nil {
		return ReconfigurePlan{}, fmt.Errorf("metadata store unavailable")
	}
	m, ok := a.meta.Load(id)
	if !ok || m.Source != modmeta.SourceNexus || m.ModID == 0 || m.FileID == 0 {
		return ReconfigurePlan{}, fmt.Errorf("%q has no Nexus provenance to reconfigure from", id)
	}
	c := a.nexusClient()
	if !c.HasKey() {
		return ReconfigurePlan{}, fmt.Errorf("set your Nexus API key in Settings first")
	}
	ctx := context.Background()

	job := a.startProgress(m.Name)
	prog := job.Emit
	archivePath, _, err := a.downloadNexusFile(ctx, c, m, m.FileID, prog)
	if err != nil {
		job.Clear()
		return ReconfigurePlan{}, err
	}

	prog(modinstall.Progress{Phase: "inspect", Message: "Reading installer options…"})
	insp, err := modinstall.Inspect(archivePath)
	job.Clear()
	if err != nil {
		os.Remove(archivePath)
		return ReconfigurePlan{}, fmt.Errorf("couldn't read installer: %w", err)
	}
	if insp.Kind != modinstall.KindFomod || insp.Fomod == nil {
		os.Remove(archivePath)
		return ReconfigurePlan{}, fmt.Errorf("this mod isn't a FOMOD installer — use Reinstall instead")
	}
	return ReconfigurePlan{ArchivePath: archivePath, Fomod: insp.Fomod, CurrentSelection: m.FomodSelection}, nil
}

// ApplyReconfigure installs the chosen FOMOD selection from a BeginReconfigure
// download into the mod's existing folder (preserving id/priority/enabled) and
// records the new selection. The temp archive is removed when done.
func (a *App) ApplyReconfigure(id, archivePath string, selectedIDs []string) error {
	if a.meta == nil {
		return fmt.Errorf("metadata store unavailable")
	}
	if !isNxmTemp(archivePath) {
		return fmt.Errorf("invalid reconfigure archive")
	}
	m, ok := a.meta.Load(id)
	if !ok {
		os.Remove(archivePath)
		return fmt.Errorf("unknown mod %q", id)
	}
	defer os.Remove(archivePath)

	a.mu.Lock()
	modsDir := a.cfg.ModsDir
	a.mu.Unlock()

	job := a.startProgress(m.Name)
	prog := job.Emit
	if err := a.installArchiveInPlace(id, modsDir, archivePath, true, selectedIDs, prog); err != nil {
		job.Clear()
		return err
	}

	m.FomodSelection = selectedIDs
	m.UpdatedAt = time.Now()
	if h, sz, herr := modmeta.HashFileMD5(archivePath); herr == nil {
		m.ArchiveName = filepath.Base(archivePath)
		m.ArchiveHash = h
		m.ArchiveSize = sz
	}
	_ = a.meta.Save(m)

	prog(modinstall.Progress{Phase: "scan", Message: "Scanning mods folder…"})
	a.rescan()
	job.Done()
	return nil
}

// DiscardReconfigure removes a BeginReconfigure temp archive — called when the
// user cancels the wizard so a multi-GB download doesn't linger.
func (a *App) DiscardReconfigure(archivePath string) {
	if isNxmTemp(archivePath) {
		os.Remove(archivePath)
	}
}

// isNxmTemp reports whether archivePath lives inside the nxm temp dir, guarding
// Apply/Discard so they can only ever touch staged downloads.
func isNxmTemp(archivePath string) bool {
	rel, err := filepath.Rel(nxmTempDir(), archivePath)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel)
}

// OpenModPage opens a mod's Nexus page in the browser (fallback when a free
// account can't auto-download an update).
func (a *App) OpenModPage(id string) {
	if a.meta == nil {
		return
	}
	if m, ok := a.meta.Load(id); ok && m.ModID != 0 {
		wailsruntime.BrowserOpenURL(a.ctx, fmt.Sprintf("https://www.nexusmods.com/%s/mods/%d", domainOf(m), m.ModID))
	}
}

// nexusDisplayName builds the name shown in the mod list from a Nexus mod-page
// title and the specific downloaded file's name. A single mod page (e.g. "Skyrim
// 3D Misc") can host many independently-installable files; using the page title
// alone makes every install look identical. When the file has its own distinct
// name we surface it — qualified by the page title for context unless the file
// name already contains it.
func nexusDisplayName(modName, fileName string) string {
	modName = strings.TrimSpace(modName)
	fileName = strings.TrimSpace(fileName)
	if fileName == "" || strings.EqualFold(fileName, modName) {
		return modName
	}
	if modName == "" || strings.Contains(strings.ToLower(fileName), strings.ToLower(modName)) {
		return fileName
	}
	return modName + " — " + fileName
}

// --- helpers ---

// emitNexusError surfaces a one-click-install failure as a toast and, when the
// failure happened mid-download, retires that job's progress row.
func (a *App) emitNexusError(job *progressHandle, msg string) {
	logNXM("nexus error: %s", msg)
	if job != nil {
		job.Clear()
	}
	if a.ctx != nil {
		wailsruntime.EventsEmit(a.ctx, "nxm-error", msg)
	}
}

// CurrentInstallJobs returns the active job set so the frontend can recover the
// progress stack if it attached its listener after jobs were already running.
func (a *App) CurrentInstallJobs() []InstallProgress {
	a.progressMu.Lock()
	defer a.progressMu.Unlock()
	list := make([]InstallProgress, 0, len(a.jobOrder))
	for _, id := range a.jobOrder {
		if j := a.jobs[id]; j != nil {
			list = append(list, *j)
		}
	}
	return list
}

func domainOf(m modmeta.Meta) string {
	if m.GameDomain != "" {
		return m.GameDomain
	}
	return nexusGameDomain
}

func findFile(r nexus.FilesResult, fileID int) nexus.FileInfo {
	for _, f := range r.Files {
		if f.FileID == fileID {
			return f
		}
	}
	return nexus.FileInfo{}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func downloadMessage(done, total int64) string {
	if total > 0 {
		return fmt.Sprintf("Downloading… %.1f / %.1f MB", float64(done)/(1<<20), float64(total)/(1<<20))
	}
	return fmt.Sprintf("Downloading… %.1f MB", float64(done)/(1<<20))
}

func sanitizeFileName(name string) string {
	name = filepath.Base(name)
	repl := func(r rune) rune {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			return '_'
		}
		return r
	}
	return strings.Map(repl, name)
}
