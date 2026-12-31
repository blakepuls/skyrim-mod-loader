package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"skyrim-mod-loader/internal/enb"
	"skyrim-mod-loader/internal/gamefind"
	"skyrim-mod-loader/internal/modinstall"
	"skyrim-mod-loader/internal/modmeta"
	"skyrim-mod-loader/internal/plugins"
	"skyrim-mod-loader/internal/rootmods"
	"skyrim-mod-loader/internal/scanner"
	"skyrim-mod-loader/internal/secret"
	"skyrim-mod-loader/internal/skse"
	"skyrim-mod-loader/internal/store"
	"skyrim-mod-loader/internal/vfs"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const gameExeName = "SkyrimSE.exe"

type App struct {
	ctx context.Context

	mu          sync.Mutex
	store       *store.Store
	meta        *modmeta.Store
	cfg         store.Config
	profile     store.Profile
	scanned     map[string]scanner.ScannedMod // id -> scanned data
	rootScanned map[string]rootmods.Item      // id -> game-root mod
	scanErr     string                        // last scan error ("" = ok)
	conflicts   []ConflictFile                // computed from scanned+profile
	conflictCnt map[string]int                // mod id -> #conflict files it participates in

	vfsMu        sync.Mutex
	vfsError     string
	vfsWriter    *vfs.SharedMemWriter
	injected     []uint32 // PIDs we remote-thread-injected into
	stagedPlugin string   // path of vfs-hook.dll we copied into Data\SKSE\Plugins (for cleanup)

	// touchedConfigs records game-config files (Plugins.txt, Skyrim.ini) we
	// rewrote this session, so they can be restored from their .pre-vfs.bak on
	// StopVfs/shutdown — leaving vanilla play clean. Guarded by vfsMu.
	touchedConfigs map[string]bool

	// pendingNexus maps a freshly-downloaded archive path (lowercased) to the
	// Nexus provenance resolved for it, so recordInstallMeta can upgrade the
	// install from "local" to full Nexus metadata once the pipeline finishes.
	nexusMu      sync.Mutex
	pendingNexus map[string]nexusProvenance
	nexusCats    map[string]map[int]string // game domain -> (Nexus category id -> name), lazily fetched
	startupNxm   string                    // nxm:// link this process was launched with, if any
	nxmReady     bool   // frontend has attached nxm/progress event listeners
	nxmQueue     []string
	nxmListener  net.Listener

	// progressMu guards the set of in-flight install/download jobs. Each job is
	// one operation (a download, an extract, a move…) and is surfaced to the UI as
	// its own row, so concurrent operations stack cleanly instead of clobbering a
	// single shared card.
	progressMu sync.Mutex
	jobs       map[string]*InstallProgress
	jobOrder   []string
	jobSeq     int
}

// --- Types exposed to frontend via Wails bindings ---

type Mod struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Enabled       bool   `json:"enabled"`
	Priority      int    `json:"priority"` // 0 = highest priority
	Path          string `json:"path"`
	FileCount     int    `json:"fileCount"`
	ConflictCount int    `json:"conflictCount"`

	// Provenance/update surface (from the metadata store; zero when unknown).
	Source          string `json:"source,omitempty"`   // "nexus" | "local"
	Version         string `json:"version,omitempty"`  // installed version, if known
	ModID           int    `json:"modId,omitempty"`    // Nexus mod id, if known
	Category        string `json:"category,omitempty"` // Nexus category name, if known
	UpdateAvailable bool   `json:"updateAvailable"`    // a newer Nexus file is known
	Fomod           bool   `json:"fomod,omitempty"`    // installed via a FOMOD installer (can be reconfigured)
}

type ConflictFile struct {
	VirtualPath string   `json:"virtualPath"` // e.g. "textures\sky.dds"
	WinnerMod   string   `json:"winnerMod"`   // mod ID that wins (highest priority)
	LoserMods   []string `json:"loserMods"`   // mod IDs that are overridden
}

type Profile struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	IsActive      bool   `json:"isActive"`
	LastMode      string `json:"lastMode"`      // "player" | "dev" ("" => player)
	HasBackground bool   `json:"hasBackground"` // a custom background image is set
	ModsEnabled   int    `json:"modsEnabled"`   // count of enabled mods in this pack
}

type VfsStatus struct {
	State         string `json:"state"` // "stopped" | "ready" | "active" | "error"
	InjectedPids  []int  `json:"injectedPids"`
	ErrorMessage  string `json:"errorMessage,omitempty"`
	ScanError     string `json:"scanError,omitempty"`
	InjectionMode string `json:"injectionMode"` // "skse" | "inject"
	PluginStaged  bool   `json:"pluginStaged"`  // SKSE plugin DLL is in place
}

type AppConfig struct {
	GamePath    string `json:"gamePath"`
	ModsDir     string `json:"modsDir"`
	SkseExe     string `json:"skseExe"`
	ProfilesDir string `json:"profilesDir"`
	VfsLogFull  bool   `json:"vfsLogFull"`
	NexusApiKey string `json:"nexusApiKey"`
}

// --- Lifecycle ---

func NewApp() *App {
	return &App{scanned: map[string]scanner.ScannedMod{}}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	// Make the Nexus "Mod Manager Download" button work out of the box, and
	// capture a link if we were launched by clicking one. Both are best-effort.
	a.startNXMForwardServer()
	if err := a.RegisterNXMHandler(); err != nil {
		logNXM("register handler failed: %v", err)
	}
	if url := findNxmArg(os.Args[1:]); url != "" {
		logNXM("startup queued nxm url=%s", redactNXMArg(url))
		a.startupNxm = url
	}

	// Reclaim disk from any extraction temp dir orphaned by a prior install that
	// was killed before its cleanup ran (nothing is installing yet at startup).
	if n, err := modinstall.SweepTempExtracts(); err == nil && n > 0 {
		fmt.Fprintf(os.Stderr, "startup: removed %d orphaned extraction temp dir(s)\n", n)
	}

	st, err := store.New()
	if err != nil {
		// Without a store the app can still render; surface via scanErr.
		a.mu.Lock()
		a.scanErr = "failed to open app data dir: " + err.Error()
		a.mu.Unlock()
		return
	}

	// Metadata store lives alongside config/profiles; a failure here is
	// non-fatal (the app works without provenance, just no updates/export data).
	if ms, merr := modmeta.NewStore(st.Root()); merr == nil {
		a.meta = ms
	} else {
		fmt.Fprintf(os.Stderr, "warning: mod metadata store unavailable: %v\n", merr)
	}

	a.mu.Lock()
	a.store = st
	a.cfg = st.LoadConfig()
	// Migrate a legacy plaintext Nexus key to DPAPI ciphertext at rest (one-time).
	if a.cfg.NexusAPIKey != "" && !secret.IsEncrypted(a.cfg.NexusAPIKey) {
		if enc, eerr := secret.Encrypt(a.cfg.NexusAPIKey); eerr == nil {
			a.cfg.NexusAPIKey = enc
		}
	}
	a.autodetectGamePathLocked() // locate Skyrim via Steam if the saved path is wrong
	a.autodetectSkseLocked()     // fill SKSE path if it's installed in the game folder
	a.profile = st.LoadProfile(a.cfg.ActiveProfile)
	a.cfg.ModsDir = resolveModsDir(st, a.cfg.ModsDir) // prefer the instance's own mods; fold external in when safe
	_ = st.SaveConfig(a.cfg)                          // persist defaults on first run
	a.mu.Unlock()

	// First run: make sure the mods dir exists so scanning succeeds.
	_ = os.MkdirAll(a.cfg.ModsDir, 0o755)

	// Detect an unclean exit (crash/reboot): the session lock survives only if
	// shutdown never ran. Mark this session as live regardless.
	uncleanExit := fileExists(a.sessionLockPath())
	a.markSessionLive()

	a.rescan()

	// Make the instance openable in MO2 from the first launch (ModOrganizer.ini
	// + the active profile's modlist.txt, written by rescan's profile save).
	// (meta.ini for each mod is mirrored by rescan.)
	a.writeInstanceManifest()

	// Point the stable tool-output junction at the active pack so external tools
	// can be configured against one path that follows whichever pack is live.
	a.repointActiveOutput()

	// One-time: fold a pre-existing global SKSE install into the per-pack system.
	a.adoptSkseIfNeeded()

	// One-time: snapshot the user's current INIs as the baseline + this pack's INI.
	a.seedPackIniIfNeeded()

	// Finish any revert interrupted by a crash/reboot (no-op if none pending).
	a.resumeVcsCheckout()

	if uncleanExit {
		a.recoverState()
	}
}

func (a *App) shutdown(ctx context.Context) {
	a.stopNXMForwardServer()
	a.StopVfs()
	// StopVfs already restores game-config backups, but call again in case a deploy
	// happened without a matching StopVfs this session.
	a.restoreGameConfigBackups()
	// Clean shutdown: drop the session lock so the next launch knows we exited OK.
	a.clearSessionLock()
}

// sessionLockPath is a marker file present while the app is running. If it survives
// to the next startup, the previous session exited uncleanly (crash/reboot) and
// recoverState should run.
func (a *App) sessionLockPath() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return ""
	}
	return filepath.Join(a.store.Root(), "session.lock")
}

func (a *App) markSessionLive() {
	if p := a.sessionLockPath(); p != "" {
		_ = os.WriteFile(p, []byte(time.Now().Format(time.RFC3339)), 0o644)
	}
}

func (a *App) clearSessionLock() {
	if p := a.sessionLockPath(); p != "" {
		_ = os.Remove(p)
	}
}

// recoverState heals on-disk state after an unclean exit: it finishes any interrupted
// root-mod deploy (rootmods replays its journal inside Reconcile) and makes the game
// root match the active profile, removes an orphan staged VFS hook, and restores the
// game-config files to their pristine backups — but only when the game isn't running,
// so a live session is never disturbed.
func (a *App) recoverState() {
	a.mu.Lock()
	gamePath := a.cfg.GamePath
	a.mu.Unlock()

	gameRunning := vfs.FindProcessByName(gameExeName) != 0

	if !gameRunning && gamePath != "" {
		stale := filepath.Join(gamePath, "Data", "SKSE", "Plugins", "vfs-hook.dll")
		if err := os.Remove(stale); err != nil && !os.IsNotExist(err) {
			fmt.Fprintf(os.Stderr, "warning: could not remove orphan staged hook: %v\n", err)
		}
		restoreConfigPaths(knownGameConfigPaths())
	}

	if err := a.reconcileRoot(); err != nil {
		fmt.Fprintf(os.Stderr, "warning: root recovery reconcile failed: %v\n", err)
	}
}

// adoptSkseIfNeeded migrates a pre-existing global SKSE install into the managed
// per-pack system. If SKSE is present in the game folder but not yet a managed
// .root\skse item, its game-root files (loader, runtime DLL, readmes) are MOVED
// into the store and enabled for the CURRENT pack only — other packs start
// without SKSE. Moving (not copying) means the immediate reconcileRoot records
// them as freshly deployed (not a shadowed vanilla file), so disabling SKSE in
// another pack truly removes the loader. Net-zero for the active setup.
//
// Skipped while the game is running (the files are locked) and once adopted.
func (a *App) adoptSkseIfNeeded() {
	a.mu.Lock()
	gamePath := a.cfg.GamePath
	storeDir := filepath.Join(a.rootStoreDirLocked(), skse.RootItemID)
	_, alreadyManaged := a.rootScanned[skse.RootItemID]
	a.mu.Unlock()

	if gamePath == "" || alreadyManaged || !skse.IsInstalled(gamePath) {
		return
	}
	if vfs.FindProcessByName(gameExeName) != 0 {
		return // don't move locked files out from under a live game
	}

	files := skse.InstalledFiles(gamePath)
	if len(files) == 0 {
		return
	}
	if err := os.MkdirAll(storeDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "warning: adopt SKSE: %v\n", err)
		return
	}
	for _, name := range files {
		if err := moveFile(filepath.Join(gamePath, name), filepath.Join(storeDir, name)); err != nil {
			fmt.Fprintf(os.Stderr, "warning: adopt SKSE %s: %v\n", name, err)
			return
		}
	}

	a.rescan() // pick up the new .root\skse item

	a.mu.Lock()
	a.cfg.SkseExe = skse.LoaderPath(gamePath)
	if a.store != nil {
		_ = a.store.SaveConfig(a.cfg)
	}
	a.enableRootModLocked(skse.RootItemID)
	a.saveProfileLocked()
	a.mu.Unlock()

	if err := a.reconcileRoot(); err != nil {
		fmt.Fprintf(os.Stderr, "warning: adopt SKSE reconcile: %v\n", err)
	}
}

// --- Mod scanning & list ---

// rescan walks the mods dir, merges results with the active profile's
// enabled/order state, persists the merged list, and recomputes conflicts.
func (a *App) rescan() {
	a.mu.Lock()
	modsDir := a.cfg.ModsDir
	a.mu.Unlock()

	mods, err := scanner.Scan(modsDir)

	a.mu.Lock()
	defer a.mu.Unlock()

	if err != nil {
		a.scanErr = fmt.Sprintf("cannot scan mods dir %q: %v", modsDir, err)
		return
	}
	a.scanErr = ""

	a.scanned = make(map[string]scanner.ScannedMod, len(mods))
	for _, m := range mods {
		a.scanned[m.ID] = m
	}

	// Merge: keep profile order/enabled for mods still on disk,
	// append newly discovered mods (disabled) at the end.
	seen := map[string]bool{}
	merged := make([]store.ModState, 0, len(mods))
	for _, ms := range a.profile.Mods {
		if _, ok := a.scanned[ms.ID]; ok {
			merged = append(merged, ms)
			seen[ms.ID] = true
		}
	}
	for _, m := range mods {
		if !seen[m.ID] {
			merged = append(merged, store.ModState{ID: m.ID, Enabled: false})
		}
	}
	a.profile.Mods = merged

	a.rescanRootLocked()

	a.persistEffectiveLoadOrderLocked()

	a.saveProfileLocked()
	a.recomputeConflictsLocked()

	// Mirror each mod's provenance out as MO2 meta.ini (off-lock; idempotent,
	// rewrites only when content changed). Only in the running app — tests don't
	// set ctx and shouldn't spawn writers racing temp-dir cleanup.
	if a.ctx != nil {
		go a.syncModMetaInis()
	}
}

// rescanRootLocked refreshes the game-root mod list from <modsDir>\.root and
// merges it with the active profile's enabled state, mirroring the Data-mod
// merge above. Caller must hold a.mu.
func (a *App) rescanRootLocked() {
	items, err := rootmods.Scan(a.rootStoreDirLocked())
	if err != nil {
		return // missing .root is fine; Scan already maps that to empty
	}
	a.rootScanned = make(map[string]rootmods.Item, len(items))
	for _, it := range items {
		a.rootScanned[it.ID] = it
	}

	seen := map[string]bool{}
	merged := make([]store.ModState, 0, len(items))
	for _, ms := range a.profile.RootMods {
		if _, ok := a.rootScanned[ms.ID]; ok {
			merged = append(merged, ms)
			seen[ms.ID] = true
		}
	}
	for _, it := range items {
		if !seen[it.ID] {
			merged = append(merged, store.ModState{ID: it.ID, Enabled: false})
		}
	}
	a.profile.RootMods = merged
}

// rootStoreDirLocked is the directory holding game-root mods. Caller must hold a.mu.
func (a *App) rootStoreDirLocked() string {
	return filepath.Join(a.cfg.ModsDir, ".root")
}

// recomputeConflictsLocked rebuilds the conflict list from the in-memory
// scan data. Caller must hold a.mu.
func (a *App) recomputeConflictsLocked() {
	claims := map[string][]string{} // virtual path -> mod ids, top-to-bottom list order

	for _, ms := range a.profile.Mods { // top-to-bottom list order
		if !ms.Enabled {
			continue
		}
		sm, ok := a.scanned[ms.ID]
		if !ok {
			continue
		}
		for _, f := range sm.Files {
			claims[f] = append(claims[f], ms.ID)
		}
	}

	a.conflicts = a.conflicts[:0]
	a.conflictCnt = map[string]int{}
	for virt, mods := range claims {
		if len(mods) < 2 {
			continue
		}
		// MO2 convention: the mod lower in the list wins, so the last claimant
		// (bottom-most in the Mods list) is the winner.
		last := len(mods) - 1
		a.conflicts = append(a.conflicts, ConflictFile{
			VirtualPath: virt,
			WinnerMod:   mods[last],
			LoserMods:   mods[:last],
		})
		for _, id := range mods {
			a.conflictCnt[id]++
		}
	}
	sort.Slice(a.conflicts, func(i, j int) bool {
		return a.conflicts[i].VirtualPath < a.conflicts[j].VirtualPath
	})
}

func (a *App) saveProfileLocked() {
	if a.store != nil {
		_ = a.store.SaveProfile(a.profile)
	}
}

// persistEffectiveLoadOrderLocked resolves the active plugin order (enabled mods
// only, master-stabilized) and stores it in the profile, so the MO2
// plugins.txt / loadorder.txt the next save writes match what actually loads.
// Caller holds a.mu.
func (a *App) persistEffectiveLoadOrderLocked() {
	a.profile.Plugins = a.loadOrderLocked()
}

func (a *App) GetMods() []Mod {
	a.mu.Lock()
	defer a.mu.Unlock()

	out := make([]Mod, 0, len(a.profile.Mods))
	for i, ms := range a.profile.Mods {
		sm, ok := a.scanned[ms.ID]
		if !ok {
			continue
		}
		mod := Mod{
			ID:            ms.ID,
			Name:          sm.Name,
			Enabled:       ms.Enabled,
			Priority:      i,
			Path:          sm.Path,
			FileCount:     len(sm.Files),
			ConflictCount: a.conflictCnt[ms.ID],
		}
		if a.meta != nil {
			if m, ok := a.meta.Load(ms.ID); ok {
				if m.Name != "" {
					mod.Name = m.Name
				}
				mod.Source = string(m.Source)
				mod.Version = m.Version
				mod.ModID = m.ModID
				mod.Category = m.Category
				mod.UpdateAvailable = m.UpdateAvailable()
				mod.Fomod = len(m.FomodSelection) > 0
			}
		}
		out = append(out, mod)
	}
	return out
}

// GetModMeta returns the full provenance/install record for a mod, or a zero
// record (with the id filled in) when none has been captured yet.
func (a *App) GetModMeta(id string) modmeta.Meta {
	if a.meta != nil {
		if m, ok := a.meta.Load(id); ok {
			return m
		}
	}
	return modmeta.Meta{ID: id, Source: modmeta.SourceLocal}
}

func (a *App) SetModEnabled(id string, enabled bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range a.profile.Mods {
		if a.profile.Mods[i].ID == id {
			a.profile.Mods[i].Enabled = enabled
			a.persistEffectiveLoadOrderLocked() // enabling/disabling changes which plugins load
			a.saveProfileLocked()
			a.recomputeConflictsLocked()
			return nil
		}
	}
	return fmt.Errorf("unknown mod: %s", id)
}

// DeleteMod permanently removes a mod: its files on disk, its metadata record,
// and its entries in the active profile (mod list + any plugins it owned). The
// folder is validated to live inside the mods directory before anything is
// removed, so a corrupt id can't delete an arbitrary directory.
func (a *App) DeleteMod(id string) error {
	a.mu.Lock()
	sm, ok := a.scanned[id]
	modsDir := a.cfg.ModsDir
	a.mu.Unlock()
	if !ok {
		return fmt.Errorf("unknown mod: %s", id)
	}

	// Safety: the mod path must be a direct child of the mods dir.
	rel, err := filepath.Rel(modsDir, sm.Path)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || strings.ContainsAny(rel, `/\`) {
		return fmt.Errorf("refusing to delete %q: not inside the mods directory", sm.Path)
	}

	// Plugins this mod owns, so we can drop them from the load order too.
	owned := map[string]bool{}
	for _, p := range sm.Plugins() {
		owned[strings.ToLower(p)] = true
	}

	if err := os.RemoveAll(sm.Path); err != nil {
		return fmt.Errorf("delete mod files: %w", err)
	}
	if a.meta != nil {
		_ = a.meta.Delete(id)
	}

	a.mu.Lock()
	kept := a.profile.Mods[:0]
	for _, ms := range a.profile.Mods {
		if ms.ID != id {
			kept = append(kept, ms)
		}
	}
	a.profile.Mods = kept
	if len(owned) > 0 {
		plugins := a.profile.Plugins[:0]
		for _, p := range a.profile.Plugins {
			if !owned[strings.ToLower(p)] {
				plugins = append(plugins, p)
			}
		}
		a.profile.Plugins = plugins
	}
	a.saveProfileLocked()
	a.mu.Unlock()

	a.rescan()
	return nil
}

func (a *App) ReorderMods(ids []string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	current := map[string]store.ModState{}
	for _, ms := range a.profile.Mods {
		current[ms.ID] = ms
	}
	reordered := make([]store.ModState, 0, len(a.profile.Mods))
	seen := map[string]bool{}
	for _, id := range ids {
		if ms, ok := current[id]; ok && !seen[id] {
			reordered = append(reordered, ms)
			seen[id] = true
		}
	}
	// Keep any mods the frontend didn't mention at the end (defensive).
	for _, ms := range a.profile.Mods {
		if !seen[ms.ID] {
			reordered = append(reordered, ms)
		}
	}
	a.profile.Mods = reordered
	a.saveProfileLocked()
	a.recomputeConflictsLocked()
	return nil
}

func (a *App) ScanMods() error {
	a.rescan()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.scanErr != "" {
		return fmt.Errorf("%s", a.scanErr)
	}
	return nil
}

// --- Game-root mods (ENB / ReShade / preloaders) ---

// RootMod is one game-root mod exposed to the frontend.
type RootMod struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	FileCount int    `json:"fileCount"`
	// Locked marks an entry the user can see is deployed but can't toggle or
	// delete from the Game Root list. Unused now SKSE is per-pack toggleable;
	// kept for forward compatibility.
	Locked bool `json:"locked,omitempty"`
	// System marks required infra (SKSE) — pinned to the top and badged, but
	// still per-pack toggleable.
	System bool `json:"system,omitempty"`
}

// RootFileEntry is one top-level entry in the game folder, classified for the
// "Scan root" view.
type RootFileEntry struct {
	Name  string `json:"name"`
	Class string `json:"class"` // "managed" | "vanilla" | "foreign"
	Owner string `json:"owner,omitempty"`
	IsDir bool   `json:"isDir"`
}

func (a *App) GetRootMods() []RootMod {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]RootMod, 0, len(a.profile.RootMods))

	for _, ms := range a.profile.RootMods {
		it, ok := a.rootScanned[ms.ID]
		if !ok {
			continue
		}
		rm := RootMod{
			ID:        ms.ID,
			Name:      it.Name,
			Enabled:   ms.Enabled,
			FileCount: len(it.Files),
		}
		// SKSE is now a real per-pack root item — toggleable, but pinned and
		// badged as required infra (folder id "skse" → friendly name).
		if ms.ID == skse.RootItemID {
			rm.Name = "SKSE"
			rm.System = true
		}
		out = append(out, rm)
	}

	// Pin required-infra (SKSE) to the top; preserve user order otherwise.
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].System && !out[j].System
	})
	return out
}

func (a *App) SetRootModEnabled(id string, enabled bool) error {
	a.mu.Lock()
	found := false
	for i := range a.profile.RootMods {
		if a.profile.RootMods[i].ID == id {
			a.profile.RootMods[i].Enabled = enabled
			a.saveProfileLocked()
			found = true
			break
		}
	}
	a.mu.Unlock()
	if !found {
		return fmt.Errorf("unknown root mod: %s", id)
	}
	return a.reconcileRoot()
}

// RestoreVanillaRoot removes every deployed root file, restores backups, and
// turns all root mods off so the next launch won't silently re-deploy them
// (the items stay installed and can be re-enabled). In-place edits are synced
// back to source first.
func (a *App) RestoreVanillaRoot() error {
	a.mu.Lock()
	gameRoot := a.cfg.GamePath
	for i := range a.profile.RootMods {
		a.profile.RootMods[i].Enabled = false
	}
	a.saveProfileLocked()
	a.mu.Unlock()
	if gameRoot == "" {
		return fmt.Errorf("game path not set")
	}
	return rootmods.RestoreVanilla(gameRoot)
}

// ScanGameRoot lists the top-level entries in the game folder, classifying each
// as managed (deployed by us), vanilla (a known stock file), or foreign.
func (a *App) ScanGameRoot() []RootFileEntry {
	a.mu.Lock()
	gameRoot := a.cfg.GamePath
	a.mu.Unlock()
	if gameRoot == "" {
		return nil
	}

	managed := map[string]string{} // top-level name -> owner
	for _, df := range rootmods.LoadManifest(gameRoot).Deployed {
		top := df.Rel
		if i := strings.IndexAny(top, `/\`); i >= 0 {
			top = top[:i]
		}
		managed[strings.ToLower(top)] = df.Owner
	}

	entries, err := os.ReadDir(gameRoot)
	if err != nil {
		return nil
	}
	out := make([]RootFileEntry, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".sml-root-") { // our manifest/backup bookkeeping
			continue
		}
		entry := RootFileEntry{Name: name, IsDir: e.IsDir()}
		switch {
		case managed[strings.ToLower(name)] != "":
			entry.Class = "managed"
			entry.Owner = managed[strings.ToLower(name)]
		case isVanillaRootName(name):
			entry.Class = "vanilla"
		default:
			entry.Class = "foreign"
		}
		out = append(out, entry)
	}
	return out
}

// isVanillaRootName reports whether a game-root entry ships with the stock game
// (or SKSE), so the Scan view can grey it out rather than flag it as foreign.
func isVanillaRootName(name string) bool {
	l := strings.ToLower(name)
	switch l {
	case "data", "skyrimse.exe", "skyrimselauncher.exe", "steam_api64.dll",
		"installscript.vdf", "high", "_commonredist", "shadercache",
		"binkw64.dll":
		return true
	}
	// SKSE files live in the game root too; classify them as known-good.
	return skse.OwnsRootName(name)
}

// InstallRootArchive extracts a root-shaped archive (or already-extracted
// folder) into the .root store and rescans. This is the "force into Game Root"
// path: unlike ProcessDrop it skips the IsRootArchive heuristic, so files the
// user explicitly adds via the Game Root view always land there instead of
// being guessed as Data mods. Returns the created item's folder name.
func (a *App) InstallRootArchive(path string) (string, error) {
	a.mu.Lock()
	rootDir := a.rootStoreDirLocked()
	modsDir := a.cfg.ModsDir
	a.mu.Unlock()
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		return "", err
	}
	job := a.startProgress(filepath.Base(path))
	prog := job.Emit
	var itemDir string
	var err error
	if isDir(path) {
		itemDir, err = modinstall.InstallFolder(path, rootDir, prog)
	} else {
		itemDir, err = modinstall.InstallSimple(path, rootDir, prog)
	}
	if err != nil {
		job.Clear()
		return "", err
	}

	// Normalize a mixed preset (ENB/ReShade) so each part lands where the game
	// expects: a Data/ portion becomes a Data mod (so e.g. NAT's EVLaS.cfg goes to
	// Data\SKSE\Plugins), and a structural folder like enbseries\ keeps its name
	// in the game root (so enbseries\W\ weather files aren't flattened onto root).
	if dataDir, wholeIsData, nerr := rootmods.NormalizeDrop(itemDir); nerr != nil {
		fmt.Fprintf(os.Stderr, "warning: normalize root drop: %v\n", nerr)
	} else if wholeIsData {
		// The dropped item is itself Data content — install it as a Data mod and
		// drop the bogus root item.
		if _, ierr := modinstall.InstallFolder(itemDir, modsDir, prog); ierr != nil {
			fmt.Fprintf(os.Stderr, "warning: install dropped Data folder as a mod: %v\n", ierr)
		} else {
			_ = os.RemoveAll(itemDir)
		}
	} else if dataDir != "" {
		// Give the Data mod a readable name derived from the preset rather than the
		// temp "<item>__data" path.
		if named := filepath.Join(filepath.Dir(dataDir), filepath.Base(itemDir)+" (Data)"); os.Rename(dataDir, named) == nil {
			dataDir = named
		}
		if _, ierr := modinstall.InstallFolder(dataDir, modsDir, prog); ierr != nil {
			fmt.Fprintf(os.Stderr, "warning: install split Data folder as a mod: %v\n", ierr)
		}
		_ = os.RemoveAll(dataDir)
	}

	prog(modinstall.Progress{Phase: "scan", Message: "Scanning root mods…"})
	a.rescan()
	job.Done()
	return filepath.Base(itemDir), nil
}

// BrowseForRootMod opens a file picker for a root-mod archive and installs the
// chosen file straight into the Game Root store, bypassing the drop heuristic.
// Returns "" if the user cancels.
func (a *App) BrowseForRootMod() (string, error) {
	src, err := wailsruntime.OpenFileDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title: "Choose a game-root mod archive",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "Mod archives (*.zip;*.7z)", Pattern: "*.zip;*.7z"},
		},
	})
	if err != nil {
		return "", err
	}
	if src == "" {
		return "", nil // cancelled
	}
	return a.InstallRootArchive(src)
}

// reconcileRoot deploys enabled root mods into the game folder and removes
// disabled ones. File I/O runs without holding a.mu. Top-of-list wins conflicts
// (consistent with the Data mod priority model).
func (a *App) reconcileRoot() error {
	a.mu.Lock()
	gameRoot := a.cfg.GamePath
	var enabled []rootmods.Item
	for _, ms := range a.profile.RootMods {
		if ms.Enabled {
			if it, ok := a.rootScanned[ms.ID]; ok {
				enabled = append(enabled, it)
			}
		}
	}
	a.mu.Unlock()
	if gameRoot == "" {
		return fmt.Errorf("game path not set")
	}
	// Reconcile lets later items override earlier; reverse so the top of the UI
	// list (highest priority) wins.
	for i, j := 0, len(enabled)-1; i < j; i, j = i+1, j-1 {
		enabled[i], enabled[j] = enabled[j], enabled[i]
	}
	_, err := rootmods.Reconcile(gameRoot, enabled)
	return err
}

// --- Conflict detection ---

func (a *App) GetConflictsForMod(modID string) []ConflictFile {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []ConflictFile{}
	for _, c := range a.conflicts {
		if c.WinnerMod == modID {
			out = append(out, c)
			continue
		}
		for _, l := range c.LoserMods {
			if l == modID {
				out = append(out, c)
				break
			}
		}
	}
	return out
}

func (a *App) GetAllConflicts() []ConflictFile {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]ConflictFile, len(a.conflicts))
	copy(out, a.conflicts)
	return out
}

// --- Load order ---

// Official masters the game always loads (never written to plugins.txt).
var officialMasters = []string{
	"Skyrim.esm", "Update.esm", "Dawnguard.esm", "HearthFires.esm", "Dragonborn.esm",
}

func isOfficialMaster(name string) bool {
	for _, m := range officialMasters {
		if strings.EqualFold(m, name) {
			return true
		}
	}
	return false
}

// availablePluginPathsLocked returns plugin name (lowercase) -> absolute path
// for all plugins in the real Data dir plus the roots of enabled mods. Data
// plugins take precedence for casing/path; a mod only adds plugins Data lacks.
func (a *App) availablePluginPathsLocked() map[string]string {
	paths := map[string]string{} // lowercase -> absolute path

	dataDir := filepath.Join(a.cfg.GamePath, "Data")
	if entries, err := os.ReadDir(dataDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() && scanner.IsPlugin(e.Name()) {
				paths[strings.ToLower(e.Name())] = filepath.Join(dataDir, e.Name())
			}
		}
	}
	for _, ms := range a.profile.Mods {
		if !ms.Enabled {
			continue
		}
		sm, ok := a.scanned[ms.ID]
		if !ok {
			continue
		}
		for _, p := range sm.Plugins() {
			key := strings.ToLower(p)
			if _, exists := paths[key]; !exists {
				paths[key] = filepath.Join(sm.Path, p)
			}
		}
	}
	// The overwrite folder is the highest-priority layer (captured tool output,
	// e.g. a generated PGPatcher.esp / DynDOLOD.esp). Scan it last and let it
	// override, so generated plugins surface in the load order and get activated
	// immediately — exactly how MO2 treats Overwrite — without first having to
	// promote the capture to a managed mod.
	if a.store != nil {
		ow := a.store.OverwriteDir(a.cfg.ActiveProfile)
		if entries, err := os.ReadDir(ow); err == nil {
			for _, e := range entries {
				if !e.IsDir() && scanner.IsPlugin(e.Name()) {
					paths[strings.ToLower(e.Name())] = filepath.Join(ow, e.Name())
				}
			}
		}
		// Generated tool output (PGPatcher.esp / DynDOLOD.esp / …) lives one
		// subfolder per tool under the pack's GenDir and is the highest-priority
		// layer, so its plugins surface and activate just like the overwrite.
		gen := a.store.GenDir(a.cfg.ActiveProfile)
		if subs, err := os.ReadDir(gen); err == nil {
			for _, s := range subs {
				if !s.IsDir() {
					continue
				}
				sub := filepath.Join(gen, s.Name())
				if entries, err := os.ReadDir(sub); err == nil {
					for _, e := range entries {
						if !e.IsDir() && scanner.IsPlugin(e.Name()) {
							paths[strings.ToLower(e.Name())] = filepath.Join(sub, e.Name())
						}
					}
				}
			}
		}
	}
	return paths
}

// GetLoadOrder returns the effective plugin order (master-stabilized, exactly
// what gets written to the game's Plugins.txt) with each plugin tagged by its
// real header flags so the UI can render the master partition without guessing
// from the extension. A plugin whose required masters aren't installed/active is
// flagged via Missing so the UI can warn that the engine will drop it.
func (a *App) GetLoadOrder() []LoadOrderEntry {
	a.mu.Lock()
	defer a.mu.Unlock()

	base, meta := a.pluginOrderLocked()
	order := stabilizeByMasters(base, meta)

	entries := make([]LoadOrderEntry, 0, len(order))
	for _, name := range order {
		m := meta[strings.ToLower(name)]
		var missing []string
		for _, req := range m.masters {
			if _, present := meta[req]; !present {
				missing = append(missing, req)
			}
		}
		entries = append(entries, LoadOrderEntry{
			Name:     name,
			IsMaster: m.isMaster,
			IsLight:  m.isLight,
			Locked:   isOfficialMaster(name),
			Missing:  missing,
		})
	}
	return entries
}

// orphanArchivesLocked returns the filenames of root-level .bsa archives among
// enabled mods whose base name matches no active plugin. Skyrim only auto-loads
// <Plugin>.bsa and <Plugin> - Textures.bsa, so an archive with no matching
// active plugin (e.g. "Foo - Main.bsa" beside "Foo.esp", or a texture-only mod
// with a standalone BSA) is silently dropped unless registered in Skyrim.ini's
// sResourceArchiveList2. Callers must hold a.mu.
func (a *App) orphanArchivesLocked() []string {
	// Debug escape hatch: set VFS_NO_ORPHAN_BSA=1 to skip orphan-BSA registration
	// for a launch, so a renamed test BSA visibly drops (then returns when unset).
	if os.Getenv("VFS_NO_ORPHAN_BSA") != "" {
		return nil
	}

	owners := map[string]bool{}
	for _, p := range a.loadOrderLocked() {
		owners[strings.ToLower(strings.TrimSuffix(p, filepath.Ext(p)))] = true
	}

	var orphans []string
	for _, ms := range a.profile.Mods {
		if !ms.Enabled {
			continue
		}
		sm, ok := a.scanned[ms.ID]
		if !ok {
			continue
		}
		for _, bsa := range sm.Archives() {
			owner := strings.ToLower(strings.TrimSuffix(bsa, filepath.Ext(bsa)))
			owner = strings.TrimSuffix(owner, " - textures")
			owner = strings.TrimSuffix(owner, " - voices")
			if !owners[owner] {
				orphans = append(orphans, bsa)
			}
		}
	}
	return orphans
}

// pluginMeta is the per-plugin load-order data parsed from its TES4 header.
type pluginMeta struct {
	casing   string   // on-disk casing
	isMaster bool     // ESM/ESL flagged or .esm/.esl extension
	isLight  bool     // ESL light-master (0x200)
	masters  []string // required masters, lowercased
}

// LoadOrderEntry is one row of the Load Order tab: the plugin name plus the
// header-derived facts the UI needs to render flag badges and enforce the
// master partition itself, instead of re-guessing master status from the file
// extension (which mis-sorts ESM-flagged ".esp" files like USSEP and every
// ".esl"). Masters are reported by their TES4 flag, matching what the engine and
// loadOrderLocked actually do.
type LoadOrderEntry struct {
	Name     string   `json:"name"`
	IsMaster bool     `json:"isMaster"`          // ESM/ESL flagged (header), or .esm/.esl
	IsLight  bool     `json:"isLight"`           // ESL light master
	Locked   bool     `json:"locked"`            // official base master — always loads first
	Missing  []string `json:"missing,omitempty"` // required masters not installed/active
}

// loadOrderLocked computes the full plugin order the engine needs:
//  1. official base masters in canonical order,
//  2. other masters (USSEP, CC content, mod-provided .esm/.esl),
//  3. normal plugins,
//
// then stabilizes so every plugin is ordered after all of its present
// masters. A master is identified by the ESM/ESL flag in its TES4 header — not
// just the file extension — because USSEP and similar ship as ESM-flagged
// ".esp" files; ordering them by extension alone drops master-dependent mods.
func (a *App) loadOrderLocked() []string {
	base, meta := a.pluginOrderLocked()
	return stabilizeByMasters(base, meta)
}

// pluginOrderLocked builds the pre-stabilization plugin order (official masters,
// other masters, normals — saved order first, then new ones alphabetically) and
// the parsed header meta for each plugin. Both loadOrderLocked and GetLoadOrder
// share it so the displayed order and the order written to the game agree.
// Caller must hold a.mu.
func (a *App) pluginOrderLocked() ([]string, map[string]pluginMeta) {
	paths := a.availablePluginPathsLocked()

	meta := make(map[string]pluginMeta, len(paths))
	for key, path := range paths {
		in, _ := plugins.Read(path) // degrades to extension-based on parse error
		meta[key] = pluginMeta{casing: in.Name, isMaster: in.IsMaster, isLight: in.IsLight, masters: in.Masters}
	}

	// Build the base ordering: official masters, other masters, then normals.
	// Within the master/normal buckets, saved order wins, then alphabetical.
	used := map[string]bool{}
	var base []string
	add := func(key string) {
		if _, ok := meta[key]; ok && !used[key] {
			base = append(base, key)
			used[key] = true
		}
	}

	for _, m := range officialMasters {
		add(strings.ToLower(m))
	}

	var alpha []string
	for key := range meta {
		alpha = append(alpha, key)
	}
	sort.Strings(alpha)

	// Masters: saved order first, then any new ones alphabetically.
	for _, p := range a.profile.Plugins {
		if key := strings.ToLower(p); meta[key].isMaster {
			add(key)
		}
	}
	for _, key := range alpha {
		if meta[key].isMaster {
			add(key)
		}
	}
	// Normal plugins: saved order first, then any new ones alphabetically.
	for _, p := range a.profile.Plugins {
		add(strings.ToLower(p))
	}
	for _, key := range alpha {
		add(key)
	}

	return base, meta
}

// stabilizeByMasters returns base reordered so each plugin appears after every
// master it requires that is also present, while otherwise preserving base
// order as closely as possible (greedy stable topological sort).
func stabilizeByMasters(base []string, meta map[string]pluginMeta) []string {
	placed := make(map[string]bool, len(base))
	result := make([]string, 0, len(base))

	for len(result) < len(base) {
		progressed := false
		for _, key := range base {
			if placed[key] {
				continue
			}
			ready := true
			for _, m := range meta[key].masters {
				if _, present := meta[m]; present && !placed[m] {
					ready = false
					break
				}
			}
			if ready {
				result = append(result, meta[key].casing)
				placed[key] = true
				progressed = true
				break // restart from the front to keep ordering greedy/stable
			}
		}
		if !progressed { // cycle or unsatisfiable: flush the rest in base order
			for _, key := range base {
				if !placed[key] {
					result = append(result, meta[key].casing)
					placed[key] = true
				}
			}
			break
		}
	}
	return result
}

func (a *App) SetLoadOrder(plugins []string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.profile.Plugins = plugins
	a.saveProfileLocked()
	return nil
}

// ImportLoadOrderFromLOOT reads the order LOOT just wrote to the game's
// Plugins.txt and adopts it as this pack's load order. LOOT runs detached and
// writes the real %LOCALAPPDATA%\…\Plugins.txt (it's outside Data\, so the VFS
// overwrite-capture never touches it); we treat that file as the authority and
// fold its order into profile.Plugins. Because loadOrderLocked uses
// profile.Plugins purely as a priority hint, this preserves LOOT's relative
// ordering within the master / normal buckets. Plugins LOOT lists that we no
// longer have are harmlessly ignored on the next compute. Returns the count of
// plugins adopted. Run LOOT, click "Apply"/"Sort" in it, then import.
func (a *App) ImportLoadOrderFromLOOT() (int, error) {
	path := pluginsTxtPath()
	if path == "" {
		return 0, fmt.Errorf("LOCALAPPDATA not set")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, fmt.Errorf("read plugins.txt: %w", err)
	}

	order := parsePluginsTxtOrder(data)
	if len(order) == 0 {
		return 0, fmt.Errorf("plugins.txt has no plugins — run LOOT and apply its sort first")
	}

	a.mu.Lock()
	a.profile.Plugins = order
	a.saveProfileLocked()
	a.mu.Unlock()
	return len(order), nil
}

// parsePluginsTxtOrder extracts the ordered plugin names from a Skyrim
// Plugins.txt: one plugin per line, an optional leading '*' marking an active
// plugin (the marker is dropped — only order is kept here), '#' comment lines
// and blanks skipped.
func parsePluginsTxtOrder(data []byte) []string {
	var order []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "*"))
		if line != "" {
			order = append(order, line)
		}
	}
	return order
}

// writePluginsTxt writes the game's plugins.txt so plugin-bearing mods
// (e.g. SkyUI) are activated. The original file is backed up once.
func (a *App) writePluginsTxt() error {
	a.mu.Lock()
	order := a.loadOrderLocked()
	a.mu.Unlock()

	path := pluginsTxtPath()
	if path == "" {
		return fmt.Errorf("LOCALAPPDATA not set")
	}

	var b strings.Builder
	b.WriteString("# Generated by Skyrim Mod Loader\r\n")
	for _, p := range order {
		if isOfficialMaster(p) {
			continue
		}
		b.WriteString("*" + p + "\r\n")
	}
	return a.writeGameConfig(path, []byte(b.String()))
}

// ensureArchiveInvalidation enables loose-file loading in Skyrim.ini. Without
// these Archive settings, Skyrim can ignore loose mesh/texture overrides even
// when the VFS exposes them before game startup.
func (a *App) ensureArchiveInvalidation(orphanBSAs []string) error {
	path := skyrimIniPath()
	if path == "" {
		return fmt.Errorf("could not locate a Documents folder for Skyrim.ini")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	values := []iniValue{
		{Key: "bInvalidateOlderFiles", Value: "1"},
		{Key: "sResourceDataDirsFinal", Value: ""},
	}
	// Register orphan-named BSAs (no matching active plugin) so Skyrim loads
	// them, preserving any archives the user already listed.
	if len(orphanBSAs) > 0 {
		existing := getIniSectionValue(string(data), "Archive", "sResourceArchiveList2")
		if merged := mergeArchiveList(existing, orphanBSAs); merged != existing {
			values = append(values, iniValue{Key: "sResourceArchiveList2", Value: merged})
		}
	}

	updated := setIniSectionValues(string(data), "Archive", values)
	if string(data) == updated {
		return nil
	}

	// Write via writeGameIni (not writeGameConfig): the Skyrim.ini is owned by the
	// active pack and must persist after the session, not be reverted to pristine
	// on StopVfs. writeGameIni still keeps a one-time .pre-loader.bak of the
	// user's original. Pack sync-back captures these keys harmlessly.
	return writeGameIni(iniSkyrim, updated)
}

// writeGameConfig rewrites a game-config file (Plugins.txt / Skyrim.ini) we manage,
// taking a one-time pristine backup to <path>.pre-vfs.bak first, writing atomically
// (temp + rename), and recording the path so restoreGameConfigBackups can revert it
// for vanilla play. A backup is only taken when the file already has content, so we
// never shadow a real original with an empty one.
func (a *App) writeGameConfig(path string, data []byte) error {
	backup := path + ".pre-vfs.bak"
	if _, err := os.Stat(backup); os.IsNotExist(err) {
		if orig, rerr := os.ReadFile(path); rerr == nil && len(orig) > 0 {
			_ = writeFileAtomic(backup, orig, 0o644)
		}
	}
	if err := writeFileAtomic(path, data, 0o644); err != nil {
		return err
	}
	a.vfsMu.Lock()
	if a.touchedConfigs == nil {
		a.touchedConfigs = map[string]bool{}
	}
	a.touchedConfigs[path] = true
	a.vfsMu.Unlock()
	return nil
}

// restoreGameConfigBackups reverts every game-config file we rewrote this session to
// its pristine .pre-vfs.bak, so launching the game outside the loader (vanilla) sees
// the user's original Plugins.txt / Skyrim.ini. Best-effort; the backups are kept so
// repeated deploy/restore cycles stay idempotent. Caller must NOT hold vfsMu.
func (a *App) restoreGameConfigBackups() {
	a.vfsMu.Lock()
	paths := a.drainTouchedConfigsLocked()
	a.vfsMu.Unlock()
	restoreConfigPaths(paths)
}

// drainTouchedConfigsLocked returns and clears the set of config files we rewrote.
// Caller must hold vfsMu.
func (a *App) drainTouchedConfigsLocked() []string {
	paths := make([]string, 0, len(a.touchedConfigs))
	for p := range a.touchedConfigs {
		paths = append(paths, p)
	}
	a.touchedConfigs = nil
	return paths
}

// restoreConfigPaths copies each path's .pre-vfs.bak back over it. Pure file IO,
// holds no locks.
func restoreConfigPaths(paths []string) {
	for _, p := range paths {
		data, err := os.ReadFile(p + ".pre-vfs.bak")
		if err != nil {
			continue // no backup (file didn't exist originally) — leave ours in place
		}
		if werr := writeFileAtomic(p, data, 0o644); werr != nil {
			fmt.Fprintf(os.Stderr, "warning: could not restore %s: %v\n", p, werr)
		}
	}
}

type iniValue struct {
	Key   string
	Value string
}

func skyrimIniPath() string {
	return gameIniPath("Skyrim.ini")
}

// skyrimLocalDir is the game's local-data folder (%LOCALAPPDATA%\Skyrim Special
// Edition) holding Plugins.txt / loadorder.txt, or "" if LOCALAPPDATA is unset.
// libloot's CreateGameHandle also needs this path.
func skyrimLocalDir() string {
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		return ""
	}
	return filepath.Join(localAppData, "Skyrim Special Edition")
}

// pluginsTxtPath is the per-user Plugins.txt the game reads, or "" if LOCALAPPDATA
// is unset.
func pluginsTxtPath() string {
	dir := skyrimLocalDir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "Plugins.txt")
}

// knownGameConfigPaths lists the game-config files we revert to pristine on crash
// recovery (from their .pre-vfs.bak). Only Plugins.txt is reverted: Skyrim.ini /
// SkyrimPrefs.ini are owned by the active pack and persist across sessions (see
// the per-pack INI lifecycle in app_packini.go), so they are NOT reverted here.
func knownGameConfigPaths() []string {
	var out []string
	if p := pluginsTxtPath(); p != "" {
		out = append(out, p)
	}
	return out
}

// gameIniPath resolves filename (e.g. "Skyrim.ini", "SkyrimPrefs.ini") inside
// the Skyrim SE config folder, preferring a path that already exists and falling
// back to the most likely location so callers can create it.
func gameIniPath(filename string) string {
	candidates := gameIniCandidates(filename)
	for _, p := range candidates {
		if fileExists(p) {
			return p
		}
	}
	if len(candidates) > 0 {
		return candidates[0]
	}
	return ""
}

func gameIniCandidates(filename string) []string {
	seen := map[string]bool{}
	var docs []string
	addDoc := func(p string) {
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		key := strings.ToLower(clean)
		if !seen[key] {
			seen[key] = true
			docs = append(docs, clean)
		}
	}

	if home, err := os.UserHomeDir(); err == nil && home != "" {
		addDoc(filepath.Join(home, "Documents"))
		addDoc(filepath.Join(home, "OneDrive", "Documents"))
	}
	if userProfile := os.Getenv("USERPROFILE"); userProfile != "" {
		addDoc(filepath.Join(userProfile, "Documents"))
		addDoc(filepath.Join(userProfile, "OneDrive", "Documents"))
	}
	if oneDrive := os.Getenv("OneDrive"); oneDrive != "" {
		addDoc(filepath.Join(oneDrive, "Documents"))
	}
	if oneDrive := os.Getenv("OneDriveConsumer"); oneDrive != "" {
		addDoc(filepath.Join(oneDrive, "Documents"))
	}

	out := make([]string, 0, len(docs))
	for _, doc := range docs {
		out = append(out, filepath.Join(doc, "My Games", "Skyrim Special Edition", filename))
	}
	return out
}

func setIniSectionValues(content, section string, values []iniValue) string {
	lines := splitIniLines(content)
	sectionStart, sectionEnd := findIniSection(lines, section)
	if sectionStart == -1 {
		if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
			lines = append(lines, "")
		}
		lines = append(lines, "["+section+"]")
		for _, v := range values {
			lines = append(lines, v.Key+"="+v.Value)
		}
		return strings.Join(lines, "\r\n") + "\r\n"
	}

	found := map[string]bool{}
	for i := sectionStart + 1; i < sectionEnd; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "#") {
			continue
		}
		eq := strings.Index(trimmed, "=")
		if eq < 0 {
			continue
		}
		key := strings.TrimSpace(trimmed[:eq])
		for _, v := range values {
			if strings.EqualFold(key, v.Key) {
				lines[i] = v.Key + "=" + v.Value
				found[strings.ToLower(v.Key)] = true
			}
		}
	}

	var missing []string
	for _, v := range values {
		if !found[strings.ToLower(v.Key)] {
			missing = append(missing, v.Key+"="+v.Value)
		}
	}
	if len(missing) > 0 {
		lines = append(lines[:sectionEnd], append(missing, lines[sectionEnd:]...)...)
	}
	return strings.Join(lines, "\r\n") + "\r\n"
}

// getIniSectionValue returns the trimmed value of key within section, or "" if
// the section or key is absent.
func getIniSectionValue(content, section, key string) string {
	lines := splitIniLines(content)
	start, end := findIniSection(lines, section)
	if start == -1 {
		return ""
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
			return strings.TrimSpace(trimmed[eq+1:])
		}
	}
	return ""
}

// mergeArchiveList appends additions to a comma-separated archive list,
// preserving existing entries and order and skipping case-insensitive
// duplicates.
func mergeArchiveList(existing string, additions []string) string {
	var list []string
	seen := map[string]bool{}
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		key := strings.ToLower(name)
		if seen[key] {
			return
		}
		seen[key] = true
		list = append(list, name)
	}
	for _, part := range strings.Split(existing, ",") {
		add(part)
	}
	for _, name := range additions {
		add(name)
	}
	return strings.Join(list, ", ")
}

func splitIniLines(content string) []string {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	normalized = strings.TrimRight(normalized, "\n")
	if normalized == "" {
		return nil
	}
	return strings.Split(normalized, "\n")
}

func findIniSection(lines []string, section string) (int, int) {
	start := -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "[") {
			continue
		}
		close := strings.Index(trimmed, "]")
		if close < 0 {
			continue
		}
		name := strings.TrimSpace(trimmed[1:close])
		if start == -1 {
			if strings.EqualFold(name, section) {
				start = i
			}
			continue
		}
		return start, i
	}
	if start == -1 {
		return -1, -1
	}
	return start, len(lines)
}

// --- Profiles ---

func (a *App) GetProfiles() []Profile {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return []Profile{{ID: "default", Name: "Default", IsActive: true}}
	}
	list := a.store.ListProfiles()
	out := make([]Profile, 0, len(list))
	foundActive := false
	for _, p := range list {
		active := p.ID == a.cfg.ActiveProfile
		foundActive = foundActive || active
		enabled := 0
		for _, m := range p.Mods {
			if m.Enabled {
				enabled++
			}
		}
		out = append(out, Profile{
			ID:            p.ID,
			Name:          p.Name,
			IsActive:      active,
			LastMode:      p.LastMode,
			HasBackground: p.Background != "",
			ModsEnabled:   enabled,
		})
	}
	if !foundActive && len(out) > 0 {
		out[0].IsActive = true
	}
	return out
}

// CreateProfile makes a new pack. When blank is true it starts from a clean
// Skyrim — no enabled mods, root mods, or plugins, and a default INI baseline
// (rescan later re-discovers on-disk mods as disabled). When false it clones the
// current pack's state.
func (a *App) CreateProfile(name string, blank bool) (Profile, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return Profile{}, fmt.Errorf("storage unavailable")
	}
	id := store.ProfileIDFromName(name)
	if id == "" {
		return Profile{}, fmt.Errorf("invalid profile name")
	}
	if _, err := os.Stat(filepath.Join(a.store.Root(), "profiles", id+".json")); err == nil {
		return Profile{}, fmt.Errorf("profile %q already exists", name)
	}
	p := store.Profile{ID: id, Name: name, LastMode: "player"}
	if !blank {
		// Clone the current profile's state.
		p.Mods = append([]store.ModState(nil), a.profile.Mods...)
		p.Plugins = append([]string(nil), a.profile.Plugins...)
		p.RootMods = append([]store.ModState(nil), a.profile.RootMods...)
	}
	if err := a.store.SaveProfile(p); err != nil {
		return Profile{}, err
	}
	enabled := 0
	for _, m := range p.Mods {
		if m.Enabled {
			enabled++
		}
	}
	return Profile{ID: id, Name: name, IsActive: false, LastMode: p.LastMode, ModsEnabled: enabled}, nil
}

func (a *App) SwitchProfile(id string) error {
	a.mu.Lock()
	if a.store == nil {
		a.mu.Unlock()
		return fmt.Errorf("storage unavailable")
	}
	prevID := a.cfg.ActiveProfile
	a.mu.Unlock()

	// Capture the outgoing pack's live INIs before we repoint, so any settings
	// changed since its last launch persist to that pack. Only meaningful once a
	// pack INI has actually been deployed (else Documents is the pristine vanilla).
	if prevID != id && iniEverDeployed() {
		a.syncPackIniBack(prevID)
	}

	a.mu.Lock()
	a.profile = a.store.LoadProfile(id)
	a.cfg.ActiveProfile = id
	_ = a.store.SaveConfig(a.cfg)
	a.mu.Unlock()

	a.rescan() // re-merge mod list under the new profile

	// Make the game root + INIs match the new profile now, not just at next
	// launch, so switching packs can't leave the previous pack's ENB/ReShade or
	// INI settings live for an external (Steam) launch. Best-effort: a deploy
	// failure must not block the switch.
	if err := a.reconcileRoot(); err != nil {
		fmt.Fprintf(os.Stderr, "warning: root mods not reconciled on switch: %v\n", err)
	}
	if iniEverDeployed() {
		a.deployPackIni(id)
	}
	a.repointActiveOutput()   // tool-output junction follows the active pack
	a.clearEnbCache()         // a cache compiled for the old pack's ENB is stale for the new one
	a.writeInstanceManifest() // keep ModOrganizer.ini's selected_profile current
	return nil
}

// clearEnbCache empties the ENB shader cache (<GamePath>\enbcache). With
// ShaderCache enabled, ENB persists compiled shaders there to avoid recompiling
// every launch — but the cache lives in the shared game root while ENB is
// per-pack, so a cache built for one pack's preset causes artifacts under
// another. Clearing on pack switch (not on same-pack relaunch, which never calls
// SwitchProfile) keeps fast relaunches while staying correct across packs. ENB
// rebuilds the cache on the next launch; best-effort.
func (a *App) clearEnbCache() {
	a.mu.Lock()
	gamePath := a.cfg.GamePath
	a.mu.Unlock()
	if gamePath == "" {
		return
	}
	dir := filepath.Join(gamePath, "enbcache")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return // no cache dir yet — nothing to clear
	}
	for _, e := range entries {
		_ = os.RemoveAll(filepath.Join(dir, e.Name()))
	}
}

func (a *App) DeleteProfile(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return fmt.Errorf("storage unavailable")
	}
	if id == a.cfg.ActiveProfile {
		return fmt.Errorf("cannot delete the active profile")
	}
	if len(a.store.ListProfiles()) <= 1 {
		return fmt.Errorf("cannot delete the last profile")
	}
	return a.store.DeleteProfile(id)
}

// SetViewMode persists which view ("player" | "dev") the active pack was last
// in, so the app can reopen the pack the way the user left it.
func (a *App) SetViewMode(mode string) error {
	if mode != "player" && mode != "dev" {
		return fmt.Errorf("invalid view mode %q", mode)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return fmt.Errorf("storage unavailable")
	}
	if a.profile.LastMode == mode {
		return nil
	}
	a.profile.LastMode = mode
	return a.store.SaveProfile(a.profile)
}

// SetProfileBackground lets the user pick an image for a pack. It copies the
// chosen file into the store's backgrounds dir, records the basename on the
// profile, and returns false if the user cancelled the dialog.
func (a *App) SetProfileBackground(id string) (bool, error) {
	if store.ProfileIDFromName(id) != id {
		return false, fmt.Errorf("invalid profile id %q", id)
	}
	a.mu.Lock()
	if a.store == nil {
		a.mu.Unlock()
		return false, fmt.Errorf("storage unavailable")
	}
	bgDir := a.store.BackgroundsDir()
	a.mu.Unlock()

	src, err := wailsruntime.OpenFileDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title: "Choose a background image",
		Filters: []wailsruntime.FileFilter{
			{DisplayName: "Images (*.png;*.jpg;*.jpeg;*.webp)", Pattern: "*.png;*.jpg;*.jpeg;*.webp"},
		},
	})
	if err != nil {
		return false, err
	}
	if src == "" {
		return false, nil // cancelled
	}

	ext := strings.ToLower(filepath.Ext(src))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp":
	default:
		return false, fmt.Errorf("unsupported background image type %q", ext)
	}
	dest := filepath.Join(bgDir, id+ext)
	data, err := os.ReadFile(src)
	if err != nil {
		return false, err
	}
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		return false, err
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	prof := a.store.LoadProfile(id)
	// Remove any previously stored image with a different extension.
	if prof.Background != "" && prof.Background != id+ext {
		_ = os.Remove(filepath.Join(bgDir, prof.Background))
	}
	prof.Background = id + ext
	if err := a.store.SaveProfile(prof); err != nil {
		return false, err
	}
	if a.profile.ID == id {
		a.profile.Background = prof.Background
	}
	return true, nil
}

// GetProfileBackground returns the pack's background image as a data URL, or ""
// if none is set.
func (a *App) GetProfileBackground(id string) (string, error) {
	if store.ProfileIDFromName(id) != id {
		return "", fmt.Errorf("invalid profile id %q", id)
	}
	a.mu.Lock()
	if a.store == nil {
		a.mu.Unlock()
		return "", nil
	}
	bgDir := a.store.BackgroundsDir()
	prof := a.store.LoadProfile(id)
	a.mu.Unlock()

	if prof.Background == "" {
		return "", nil
	}
	data, err := os.ReadFile(filepath.Join(bgDir, prof.Background))
	if err != nil {
		return "", nil // image missing; treat as unset
	}
	mime := "image/png"
	switch strings.ToLower(filepath.Ext(prof.Background)) {
	case ".jpg", ".jpeg":
		mime = "image/jpeg"
	case ".webp":
		mime = "image/webp"
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

// --- VFS lifecycle ---

func (a *App) GetVfsStatus() VfsStatus {
	a.vfsMu.Lock()
	defer a.vfsMu.Unlock()

	// Prune PIDs of processes that have exited.
	alive := a.injected[:0]
	for _, pid := range a.injected {
		if vfs.IsProcessAlive(pid) {
			alive = append(alive, pid)
		}
	}
	a.injected = alive

	// Collect the active PIDs from both paths: our own remote-thread injections
	// and (for SKSE-plugin mode, where we never inject) whatever the hook log
	// reports as a live attached process.
	active := map[uint32]bool{}
	for _, p := range a.injected {
		active[p] = true
	}
	if hl := vfs.ReadHookLog(); hl.Attached && !hl.Detached && hl.Pid != 0 {
		if pid := uint32(hl.Pid); vfs.IsProcessAlive(pid) {
			active[pid] = true
		}
	}

	pids := make([]int, 0, len(active))
	for p := range active {
		pids = append(pids, int(p))
	}
	sort.Ints(pids)

	staged := a.stagedPlugin != "" && fileExists(a.stagedPlugin)

	state := "stopped"
	switch {
	case a.vfsError != "":
		state = "error"
	case len(pids) > 0:
		state = "active"
	case a.vfsWriter != nil || staged:
		state = "ready"
	}

	a.mu.Lock()
	scanErr := a.scanErr
	mode := a.injectionModeLocked()
	a.mu.Unlock()

	return VfsStatus{
		State:         state,
		InjectedPids:  pids,
		ErrorMessage:  a.vfsError,
		ScanError:     scanErr,
		InjectionMode: mode,
		PluginStaged:  staged,
	}
}

// injectionModeLocked reports which launch path the current config uses.
// "skse" means launch the SKSE loader through the early-injection provider;
// "inject" means direct Skyrim launch, with runtime injection only if already running.
// Caller must hold a.mu.
func (a *App) injectionModeLocked() string {
	if a.cfg.SkseExe != "" && fileExists(a.cfg.SkseExe) {
		return "skse"
	}
	return "inject"
}

// autodetectGamePathLocked locates the Skyrim SE install via Steam when the
// configured game path doesn't actually contain SkyrimSE.exe. Caller holds a.mu.
func (a *App) autodetectGamePathLocked() {
	if fileExists(filepath.Join(a.cfg.GamePath, "SkyrimSE.exe")) {
		return
	}
	if p, ok := gamefind.FindSkyrimSE(); ok {
		a.cfg.GamePath = p
	}
}

// DetectGamePath returns the auto-detected Skyrim SE folder, or "" if not found.
// Used by the "Auto-detect" button in Settings.
func (a *App) DetectGamePath() string {
	if p, ok := gamefind.FindSkyrimSE(); ok {
		return p
	}
	return ""
}

// autodetectSkseLocked fills in SkseExe from the game folder when it isn't
// already set to an existing file. SKSE's loader is installed next to
// SkyrimSE.exe, so this lets the SKSE path "just work" once SKSE is installed —
// no manual path entry. Caller must hold a.mu.
func (a *App) autodetectSkseLocked() {
	if a.cfg.SkseExe != "" && fileExists(a.cfg.SkseExe) {
		return
	}
	candidate := filepath.Join(a.cfg.GamePath, "skse64_loader.exe")
	if fileExists(candidate) {
		a.cfg.SkseExe = candidate
	}
}

func (a *App) skseMode() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.injectionModeLocked() == "skse"
}

// stageSksePlugin copies vfs-hook.dll into <game>\Data\SKSE\Plugins so SKSE
// loads it as a plugin on next launch. Returns the destination path.
func (a *App) stageSksePlugin() (string, error) {
	provider, err := vfs.NewProvider()
	if err != nil {
		return "", err
	}
	src := provider.HookDll()
	if !fileExists(src) {
		return "", fmt.Errorf("vfs-hook.dll not found at %s — run 'make vfs'", src)
	}

	a.mu.Lock()
	gamePath := a.cfg.GamePath
	a.mu.Unlock()

	dstDir := filepath.Join(gamePath, "Data", "SKSE", "Plugins")
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return "", fmt.Errorf("create %s: %w", dstDir, err)
	}
	dst := filepath.Join(dstDir, "vfs-hook.dll")

	if err := copyFile(src, dst); err != nil {
		// If the game already has the plugin loaded, the file is locked but
		// already up to date — treat that as success.
		if fileExists(dst) {
			fmt.Fprintf(os.Stderr, "warning: could not refresh staged SKSE plugin (in use?): %v\n", err)
		} else {
			return "", fmt.Errorf("copy SKSE plugin: %w", err)
		}
	}

	a.vfsMu.Lock()
	a.stagedPlugin = dst
	a.vfsMu.Unlock()
	return dst, nil
}

// deployMap serializes the current virtual file map into shared memory and
// refreshes plugins.txt. It does NOT inject.
func (a *App) deployMap() error {
	a.mu.Lock()
	cfg := a.cfg
	// Loose-file conflicts follow the MO2 convention: the mod LOWER in the Mods
	// list wins. BuildMap resolves "lower Priority value wins", so invert the
	// list index — the bottom-most mod gets the smallest (winning) priority.
	n := len(a.profile.Mods)
	inputs := make([]vfs.ModInput, 0, n)
	for i, ms := range a.profile.Mods {
		sm, ok := a.scanned[ms.ID]
		if !ok {
			continue
		}
		inputs = append(inputs, vfs.ModInput{
			ID:       ms.ID,
			Path:     sm.Path,
			Priority: n - 1 - i,
			Enabled:  ms.Enabled,
		})
	}
	orphanBSAs := a.orphanArchivesLocked()
	a.mu.Unlock()

	// Fold this pack's generated tool output (PGPatcher/DynDOLOD/…) in above all
	// mods so generated meshes override the originals they patched. Scanned off
	// the lock (filesystem walk).
	inputs = composeVfsInputs(inputs, a.activeGenOverlays(cfg.ActiveProfile))

	if _, err := os.Stat(filepath.Join(cfg.GamePath, "Data")); err != nil {
		return fmt.Errorf("game Data folder not found at %q — check the game path in Settings", cfg.GamePath)
	}

	gameDataPath := filepath.Join(cfg.GamePath, "Data")
	vfsMap, err := vfs.BuildMap(gameDataPath, inputs)
	if err != nil {
		return fmt.Errorf("build map: %w", err)
	}

	// Point the VFS at this pack's overwrite directory so any Data writes the
	// game or a launched tool makes are captured there instead of polluting the
	// real game folder or mutating mod sources. Created up front so the hook's
	// content probe and enumeration overlay have a real directory to read.
	if a.store != nil {
		overwriteDir := a.store.OverwriteDir(cfg.ActiveProfile)
		if err := os.MkdirAll(overwriteDir, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "warning: could not create overwrite dir: %v\n", err)
		} else {
			vfsMap.OverwritePath = overwriteDir
		}
	}
	// Keep the stable "output-active" junction pointed at this pack's generated-
	// output area (and the per-tool subfolders created) so a tool we're about to
	// launch (PGPatcher/DynDOLOD/…) writes into the active pack, not a previous one.
	a.repointActiveOutput()

	a.vfsMu.Lock()
	if a.vfsWriter == nil {
		a.vfsWriter = vfs.NewSharedMemWriter()
	}
	writer := a.vfsWriter
	a.vfsMu.Unlock()

	if err := writer.Write(vfsMap); err != nil {
		return fmt.Errorf("write shared memory: %w", err)
	}

	// Deploy the active pack's INIs into Documents (first deploy backs up the
	// user's original), so this launch uses this pack's settings. Archive
	// invalidation then overlays its keys on top of the pack's Skyrim.ini.
	a.deployPackIni(cfg.ActiveProfile)

	if err := a.writePluginsTxt(); err != nil {
		// Non-fatal: texture-only mod setups work without plugins.txt
		fmt.Fprintf(os.Stderr, "warning: plugins.txt not written: %v\n", err)
	}
	if err := a.ensureArchiveInvalidation(orphanBSAs); err != nil {
		return fmt.Errorf("enable loose-file loading: %w", err)
	}

	a.vfsMu.Lock()
	a.vfsError = ""
	a.vfsMu.Unlock()
	return nil
}

// injectInto injects the hook DLL into the given PID and records it.
func (a *App) injectInto(pid uint32) error {
	provider, err := vfs.NewProvider()
	if err != nil {
		return err
	}
	output, err := provider.InjectPID(pid)
	if err != nil {
		return fmt.Errorf("inject into PID %d: %w\n%s", pid, err, output)
	}
	a.vfsMu.Lock()
	already := false
	for _, p := range a.injected {
		if p == pid {
			already = true
		}
	}
	if !already {
		a.injected = append(a.injected, pid)
	}
	a.vfsError = ""
	a.vfsMu.Unlock()
	return nil
}

// DeployVfs publishes the virtual file map. If the game is already running it
// injects immediately as a best-effort fallback; normal launches use early
// provider injection.
func (a *App) DeployVfs() error {
	if err := a.deployMap(); err != nil {
		return a.setVfsError(err)
	}
	if pid := vfs.FindProcessByName(gameExeName); pid != 0 {
		if err := a.injectInto(pid); err != nil {
			return a.setVfsError(err)
		}
	}
	return nil
}

func (a *App) StopVfs() error {
	// Capture INI edits the just-finished session made (graphics tweaks the game
	// writes to SkyrimPrefs.ini, launcher edits) back into the active pack, before
	// we take any locks. No-op until a pack INI has been deployed at least once.
	if iniEverDeployed() {
		a.mu.Lock()
		active := a.cfg.ActiveProfile
		a.mu.Unlock()
		a.syncPackIniBack(active)
	}

	a.vfsMu.Lock()
	defer a.vfsMu.Unlock()
	if a.vfsWriter != nil {
		a.vfsWriter.Close()
		a.vfsWriter = nil
	}
	// Remove the staged SKSE plugin so a future un-deployed launch is clean.
	// Best-effort: if the game still holds it open the removal fails harmlessly.
	if a.stagedPlugin != "" {
		if err := os.Remove(a.stagedPlugin); err != nil && !os.IsNotExist(err) {
			fmt.Fprintf(os.Stderr, "warning: could not remove staged SKSE plugin: %v\n", err)
		}
		a.stagedPlugin = ""
	}
	a.injected = nil
	a.vfsError = ""

	// Revert Plugins.txt to its pristine backup so vanilla play is clean once we're
	// no longer driving the game. (The INIs are pack-owned and intentionally left
	// in place — see the per-pack INI lifecycle.) We already hold vfsMu, so drain
	// under the lock and do the file IO without re-locking.
	paths := a.drainTouchedConfigsLocked()
	restoreConfigPaths(paths)
	return nil
}

// CloseGame terminates the running Skyrim process. It targets both the PIDs we
// injected and any live SkyrimSE.exe found by name, so it works whether the game
// was launched through us or externally. Returns nil if nothing is running.
func (a *App) CloseGame() error {
	pids := map[uint32]bool{}

	a.vfsMu.Lock()
	for _, pid := range a.injected {
		pids[pid] = true
	}
	a.vfsMu.Unlock()

	if hl := vfs.ReadHookLog(); hl.Attached && !hl.Detached && hl.Pid != 0 {
		pids[uint32(hl.Pid)] = true
	}
	if pid := vfs.FindProcessByName(gameExeName); pid != 0 {
		pids[pid] = true
	}

	var firstErr error
	for pid := range pids {
		if err := vfs.TerminateProcess(pid); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("terminate PID %d: %w", pid, err)
		}
	}

	a.vfsMu.Lock()
	a.injected = nil
	a.vfsMu.Unlock()

	if firstErr != nil {
		return a.setVfsError(firstErr)
	}
	return nil
}

// LaunchSkyrim publishes the map and starts the game through the provider so
// vfs-hook.dll is loaded before the target process entry point runs.
func (a *App) LaunchSkyrim() error {
	a.mu.Lock()
	cfg := a.cfg
	a.mu.Unlock()

	// ALWAYS (re)publish the map so it reflects the currently enabled mods. The
	// game captures the map once at injection, so reusing a stale deploy would
	// silently drop any mod enabled since the last launch. deployMap is cheap and
	// idempotent (it rewrites the same shared-memory section).
	if err := a.deployMap(); err != nil {
		return a.setVfsError(err)
	}

	// Deploy enabled game-root mods (ENB/ReShade/preloaders) into the game
	// folder. Non-fatal: a root-deploy failure shouldn't block launching.
	if err := a.reconcileRoot(); err != nil {
		fmt.Fprintf(os.Stderr, "warning: root mods not deployed: %v\n", err)
	}

	if a.skseMode() {
		return a.launchViaSkse(cfg)
	}
	return a.launchViaInjection(cfg)
}

// launchViaSkse starts the SKSE loader with vfs-hook.dll already loaded.
// The hook propagates itself into the suspended SkyrimSE.exe child before resume.
func (a *App) launchViaSkse(cfg store.Config) error {
	if !fileExists(cfg.SkseExe) {
		return a.setVfsError(fmt.Errorf("SKSE loader not found: %s", cfg.SkseExe))
	}

	provider, err := vfs.NewProvider()
	if err != nil {
		return a.setVfsError(err)
	}
	output, err := provider.LaunchWithDll(cfg.SkseExe, cfg.LogFull)
	if err != nil {
		return a.setVfsError(fmt.Errorf("launch SKSE with VFS %s: %w\n%s", cfg.SkseExe, err, output))
	}
	a.vfsMu.Lock()
	a.vfsError = ""
	a.vfsMu.Unlock()
	return nil
}

// launchViaInjection starts SkyrimSE.exe with vfs-hook.dll loaded before entry.
func (a *App) launchViaInjection(cfg store.Config) error {
	// If the game is already running, just (re)inject.
	if pid := vfs.FindProcessByName(gameExeName); pid != 0 {
		if err := a.injectInto(pid); err != nil {
			return a.setVfsError(err)
		}
		return nil
	}

	exePath := filepath.Join(cfg.GamePath, gameExeName)
	if !fileExists(exePath) {
		return a.setVfsError(fmt.Errorf("game executable not found: %s — set the game path in Settings", exePath))
	}

	provider, err := vfs.NewProvider()
	if err != nil {
		return a.setVfsError(err)
	}
	output, err := provider.LaunchWithDll(exePath, cfg.LogFull)
	if err != nil {
		return a.setVfsError(fmt.Errorf("launch %s with VFS: %w\n%s", exePath, err, output))
	}
	a.vfsMu.Lock()
	a.vfsError = ""
	a.vfsMu.Unlock()
	return nil
}

// GetInjectionLog returns the parsed hook DLL log — live proof of redirects.
func (a *App) GetInjectionLog() vfs.HookLog {
	return vfs.ReadHookLog()
}

// setVfsError records error state and returns the error.
func (a *App) setVfsError(err error) error {
	a.vfsMu.Lock()
	a.vfsError = err.Error()
	a.vfsMu.Unlock()
	return err
}

// --- Config ---

func (a *App) GetConfig() AppConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	profilesDir := ""
	if a.store != nil {
		profilesDir = filepath.Join(a.store.Root(), "profiles")
	}
	return AppConfig{
		GamePath:    a.cfg.GamePath,
		ModsDir:     a.cfg.ModsDir,
		SkseExe:     a.cfg.SkseExe,
		ProfilesDir: profilesDir,
		VfsLogFull:  a.cfg.LogFull,
		NexusApiKey: decryptNexusKey(a.cfg.NexusAPIKey),
	}
}

// decryptNexusKey turns the stored (DPAPI-encrypted or legacy plaintext) Nexus key
// into usable plaintext. A decryption failure yields "" rather than a broken key.
func decryptNexusKey(stored string) string {
	k, err := secret.Decrypt(stored)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: could not decrypt Nexus API key: %v\n", err)
		return ""
	}
	return k
}

func (a *App) SaveConfig(cfg AppConfig) error {
	a.mu.Lock()
	if a.store == nil {
		a.mu.Unlock()
		return fmt.Errorf("storage unavailable")
	}
	modsDirChanged := !strings.EqualFold(a.cfg.ModsDir, cfg.ModsDir)
	gamePathChanged := !strings.EqualFold(a.cfg.GamePath, cfg.GamePath)
	a.cfg.GamePath = strings.TrimSpace(cfg.GamePath)
	a.cfg.ModsDir = strings.TrimSpace(cfg.ModsDir)
	a.cfg.SkseExe = strings.TrimSpace(cfg.SkseExe)
	a.cfg.LogFull = cfg.VfsLogFull
	if enc, eerr := secret.Encrypt(strings.TrimSpace(cfg.NexusApiKey)); eerr == nil {
		a.cfg.NexusAPIKey = enc
	} else {
		fmt.Fprintf(os.Stderr, "warning: could not encrypt Nexus API key, storing as-is: %v\n", eerr)
		a.cfg.NexusAPIKey = strings.TrimSpace(cfg.NexusApiKey)
	}
	// If the user pointed us at a new game folder and didn't set SKSE
	// explicitly, auto-detect it there. (We respect a deliberately blank SKSE
	// when the game path is unchanged — that selects Inject mode.)
	if gamePathChanged && a.cfg.SkseExe == "" {
		a.autodetectSkseLocked()
	}
	err := a.store.SaveConfig(a.cfg)
	a.mu.Unlock()
	if err != nil {
		return err
	}
	if modsDirChanged {
		_ = os.MkdirAll(cfg.ModsDir, 0o755)
		a.rescan()
	}
	a.writeInstanceManifest() // gamePath / mod_directory may have changed
	return nil
}

// GetInstancePath returns the active instance folder (the relocatable,
// MO2-layout root that holds everything: mods, profiles, INIs, overwrite, VCS).
func (a *App) GetInstancePath() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return ""
	}
	return a.store.InstanceRoot()
}

// MoveInstance opens a folder picker and relocates the whole instance there.
// Returns the new instance path, or "" if the user cancelled.
func (a *App) MoveInstance() (string, error) {
	dest, err := wailsruntime.OpenDirectoryDialog(a.ctx, wailsruntime.OpenDialogOptions{
		Title: "Choose a folder for your instance (mods, profiles, and settings move here)",
	})
	if err != nil {
		return "", err
	}
	if dest == "" {
		return "", nil // cancelled
	}
	// Refuse to dump the instance into an unrelated non-empty folder; allow an
	// empty folder or one that's already this kind of instance.
	if !dirEmpty(dest) && !fileExists(filepath.Join(dest, dotSml)) {
		return "", fmt.Errorf("pick an empty folder (or make a new one) — %q already has files in it", dest)
	}
	if err := a.RelocateInstance(dest); err != nil {
		return "", err
	}
	return dest, nil
}

// dotSml mirrors store's private app-state dir name, used to recognize an
// existing instance folder.
const dotSml = ".sml"

// RelocateInstance copies the entire instance (mods + all app state) into dest,
// repoints the app at dest, and reloads — so the user can move their whole setup
// to another drive in one action. Progress streams over the "install-progress"
// channel so the UI shows it live. The original instance is left intact for the
// user to delete once they've confirmed the move; nothing is destroyed here.
func (a *App) RelocateInstance(dest string) error {
	a.mu.Lock()
	if a.store == nil {
		a.mu.Unlock()
		return fmt.Errorf("storage unavailable")
	}
	src := a.store.InstanceRoot()
	a.mu.Unlock()

	dest = strings.TrimSpace(dest)
	if dest == "" {
		return fmt.Errorf("destination folder is empty")
	}
	if equalPath(dest, src) {
		return fmt.Errorf("destination is the same as the current instance")
	}
	if isSubPath(src, dest) {
		return fmt.Errorf("destination cannot be inside the current instance")
	}
	if vfs.FindProcessByName(gameExeName) != 0 {
		return fmt.Errorf("close Skyrim before moving the instance")
	}

	if err := os.MkdirAll(dest, 0o755); err != nil {
		return fmt.Errorf("create destination: %w", err)
	}

	job := a.startProgress("Moving instance")
	job.Set("migrate", "Scanning files…", 0, 0)
	prog := modinstall.ProgressFunc(func(p modinstall.Progress) {
		p.Phase = "migrate" // CopyTree leaves phase blank; Emit throttles per-file spam
		job.Emit(p)
	})
	if err := modinstall.CopyTree(src, dest, prog); err != nil {
		job.Clear()
		return fmt.Errorf("copy instance to %q: %w", dest, err)
	}

	// Point future launches at the new location and re-open the store there.
	if err := store.SetInstancePointer(dest); err != nil {
		job.Clear()
		return fmt.Errorf("record new instance location: %w", err)
	}
	st, err := store.New()
	if err != nil {
		job.Clear()
		return fmt.Errorf("open moved instance: %w", err)
	}
	var meta *modmeta.Store
	if ms, merr := modmeta.NewStore(st.Root()); merr == nil {
		meta = ms
	}

	a.mu.Lock()
	a.store = st
	if meta != nil {
		a.meta = meta
	}
	a.cfg = st.LoadConfig()
	// The mods were copied inside the instance, so point at the new instance's
	// own mods folder (otherwise mod_directory/VFS keep reading the old location).
	a.cfg.ModsDir = resolveModsDir(st, a.cfg.ModsDir)
	a.profile = st.LoadProfile(a.cfg.ActiveProfile)
	_ = st.SaveConfig(a.cfg)
	a.mu.Unlock()

	a.rescan()
	a.writeInstanceManifest() // rewrite ModOrganizer.ini with the corrected mod_directory
	job.Done()
	return nil
}

// resolveModsDir decides which mods folder the app should use. The instance is
// meant to be self-contained, so a populated <instance>\mods always wins (this
// self-heals after a move, where the mods were copied inside but the saved path
// still pointed at the old location). Only when the instance's mods dir is empty
// do we keep/fold in an external folder.
func resolveModsDir(st *store.Store, current string) string {
	if !dirEmpty(st.ModsDir()) {
		return st.ModsDir()
	}
	return consolidateModsIntoInstance(st, current)
}

// consolidateModsIntoInstance folds an external mods folder into the instance's
// own mods\ dir when that can be done instantly and safely (same volume, empty
// target) — so a fresh or migrated instance becomes self-contained. Anything
// riskier (cross-volume, non-empty target) is left where it is: the instance's
// mod_directory simply points at the external path, which is still valid MO2.
// Never copies gigabytes silently at startup. Returns the mods path to use.
func consolidateModsIntoInstance(st *store.Store, modsDir string) string {
	dest := st.ModsDir()
	modsDir = strings.TrimSpace(modsDir)
	if modsDir == "" || equalPath(modsDir, dest) {
		return dest
	}
	if !isDir(modsDir) || !dirEmpty(dest) {
		return modsDir // nothing to move, or target already has content
	}
	// Drop the empty placeholder so Rename can put the source in its place; a
	// rename only succeeds on the same volume (instant, atomic). Cross-volume
	// fails cleanly and we stay external.
	if err := os.Remove(dest); err != nil {
		return modsDir
	}
	if err := os.Rename(modsDir, dest); err != nil {
		_ = os.MkdirAll(dest, 0o755)
		return modsDir
	}
	return dest
}

// equalPath reports whether two paths point at the same location (case-insensitive,
// cleaned — matches Windows semantics).
func equalPath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// isSubPath reports whether child lies inside parent (or equals it).
func isSubPath(parent, child string) bool {
	rel, err := filepath.Rel(filepath.Clean(parent), filepath.Clean(child))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// dirEmpty reports whether path is a directory with no entries (or doesn't exist).
func dirEmpty(path string) bool {
	entries, err := os.ReadDir(path)
	if err != nil {
		return true // missing == nothing in the way
	}
	return len(entries) == 0
}

// --- Mod installation from archives / folders (drag & drop) ---

// DropResult tells the frontend what happened with a dropped path.
type DropResult struct {
	Kind    string                  `json:"kind"` // "installed" | "fomod" | "root"
	ModName string                  `json:"modName,omitempty"`
	Path    string                  `json:"path,omitempty"` // archive path, for the FOMOD / root confirm
	Fomod   *modinstall.FomodConfig `json:"fomod,omitempty"`
}

// ProcessDrop handles one file/folder dropped onto the window. Both archives
// and already-extracted folders are inspected the same way: FOMOD installers
// are returned so the frontend can open the options wizard, everything else is
// installed immediately. Live progress is streamed via "install-progress".
func (a *App) ProcessDrop(path string) (DropResult, error) {
	if !modinstall.IsSupportedArchive(path) && !isDir(path) {
		return DropResult{}, fmt.Errorf("%s isn't a mod archive (.zip/.7z/.rar) or a mod folder", filepath.Base(path))
	}

	title := filepath.Base(path)
	job := a.startProgress(title)
	prog := job.Emit
	prog(modinstall.Progress{Phase: "inspect", Message: "Looking inside " + title + "…"})

	insp, err := modinstall.Inspect(path)
	if err != nil {
		job.Clear()
		return DropResult{}, err
	}

	// FOMOD: hand back to the frontend to run the options wizard.
	if insp.Kind == modinstall.KindFomod {
		job.Clear()
		return DropResult{Kind: "fomod", Path: path, Fomod: insp.Fomod}, nil
	}

	// Root-shaped (ENB/ReShade/preloader/.asi): hand back for a confirm rather
	// than installing as a Data mod. A listing failure just falls through to the
	// normal Data-mod path.
	if names, nerr := modinstall.ArchiveNames(path); nerr == nil && rootmods.IsRootArchive(names) {
		job.Clear()
		return DropResult{Kind: "root", Path: path}, nil
	}

	a.mu.Lock()
	modsDir := a.cfg.ModsDir
	a.mu.Unlock()

	var modDir string
	archivePath := path
	if isDir(path) {
		modDir, err = modinstall.InstallFolder(path, modsDir, prog)
		archivePath = "" // folder drop: no source archive to hash
	} else {
		modDir, err = modinstall.InstallSimple(path, modsDir, prog)
	}
	if err != nil {
		job.Clear()
		return DropResult{}, err
	}
	a.recordInstallMeta(modDir, archivePath, nil)

	prog(modinstall.Progress{Phase: "scan", Message: "Scanning mods folder…"})
	a.rescan()
	job.Done()
	return DropResult{Kind: "installed", ModName: filepath.Base(modDir)}, nil
}

// InspectArchive looks inside a dropped archive and reports whether it is a
// simple mod or a FOMOD installer (with its option wizard).
func (a *App) InspectArchive(path string) (modinstall.Inspection, error) {
	insp, err := modinstall.Inspect(path)
	if err != nil {
		return modinstall.Inspection{}, err
	}
	return *insp, nil
}

// GetFomodImage extracts a single image referenced by a FOMOD installer and
// returns it as a base64 data: URI for inline display in the options wizard.
// entry is the archive-relative path resolved during InspectArchive. An empty
// entry yields an empty string (no image).
func (a *App) GetFomodImage(archivePath, entry string) (string, error) {
	if strings.TrimSpace(entry) == "" {
		return "", nil
	}
	data, err := modinstall.ReadArchiveFile(archivePath, entry)
	if err != nil {
		return "", err
	}
	return "data:" + imageMime(entry) + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

// GetFomodImages extracts several FOMOD preview images in a single pass and
// returns each as a base64 data: URI keyed by its archive entry. The wizard
// calls this once with every image in the installer, so a solid archive is
// decompressed only once instead of once per image — the difference between
// instant previews and a crawl on multi-GB mods. Entries that can't be read are
// simply absent from the result.
func (a *App) GetFomodImages(archivePath string, entries []string) (map[string]string, error) {
	seen := map[string]bool{}
	want := make([]string, 0, len(entries))
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e == "" || seen[e] {
			continue
		}
		seen[e] = true
		want = append(want, e)
	}
	if len(want) == 0 {
		return map[string]string{}, nil
	}
	data, err := modinstall.ReadArchiveFiles(archivePath, want)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(data))
	for entry, b := range data {
		out[entry] = "data:" + imageMime(entry) + ";base64," + base64.StdEncoding.EncodeToString(b)
	}
	return out, nil
}

// imageMime maps a file extension to an image MIME type for data: URIs.
func imageMime(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".bmp":
		return "image/bmp"
	case ".webp":
		return "image/webp"
	default:
		return "application/octet-stream"
	}
}

// InstallSimpleArchive extracts a non-FOMOD archive into the mods folder and
// rescans. Returns the created mod's folder name.
func (a *App) InstallSimpleArchive(path string) (string, error) {
	a.mu.Lock()
	modsDir := a.cfg.ModsDir
	a.mu.Unlock()
	job := a.startProgress(filepath.Base(path))
	prog := job.Emit
	modDir, err := modinstall.InstallSimple(path, modsDir, prog)
	if err != nil {
		job.Clear()
		return "", err
	}
	a.recordInstallMeta(modDir, path, nil)
	prog(modinstall.Progress{Phase: "scan", Message: "Scanning mods folder…"})
	a.rescan()
	job.Done()
	return filepath.Base(modDir), nil
}

// InstallFomodArchive runs the FOMOD engine with the chosen option IDs, extracts
// the resulting files into the mods folder, and rescans.
func (a *App) InstallFomodArchive(path string, selectedIDs []string) (string, error) {
	a.mu.Lock()
	modsDir := a.cfg.ModsDir
	a.mu.Unlock()
	job := a.startProgress(filepath.Base(path))
	prog := job.Emit
	modDir, err := modinstall.InstallFomod(path, modsDir, selectedIDs, prog)
	if err != nil {
		job.Clear()
		return "", err
	}
	a.recordInstallMeta(modDir, path, selectedIDs)
	prog(modinstall.Progress{Phase: "scan", Message: "Scanning mods folder…"})
	a.rescan()
	job.Done()
	return filepath.Base(modDir), nil
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// recordInstallMeta writes/updates the provenance record for a freshly
// installed mod. Local installs capture the archive name + MD5 (for later Nexus
// md5 backfill and export integrity) and the FOMOD selection (for reproducible
// reinstalls). Existing Nexus provenance is preserved across reinstalls/updates.
// Best-effort: a metadata failure must never fail an install.
func (a *App) recordInstallMeta(modDir, archivePath string, fomodSel []string) {
	if a.meta == nil || modDir == "" {
		return
	}
	id := filepath.Base(modDir)

	m := modmeta.Meta{
		ID:             id,
		Name:           id,
		Source:         modmeta.SourceLocal,
		FomodSelection: fomodSel,
		InstalledAt:    time.Now(),
	}

	// Carry forward Nexus provenance when reinstalling/updating a known mod so a
	// re-drop doesn't wipe out its update-checking data.
	if old, ok := a.meta.Load(id); ok {
		m.Source = old.Source
		m.Name = old.Name
		m.GameDomain, m.ModID, m.FileID = old.GameDomain, old.ModID, old.FileID
		m.Version, m.Author, m.Category = old.Version, old.Author, old.Category
		m.LatestFileID, m.LatestVersion, m.CheckedAt = old.LatestFileID, old.LatestVersion, old.CheckedAt
		m.Endorsed = old.Endorsed
		if !old.InstalledAt.IsZero() {
			m.InstalledAt = old.InstalledAt
		}
		m.UpdatedAt = time.Now()
	}

	if archivePath != "" && modinstall.IsSupportedArchive(archivePath) {
		m.ArchiveName = filepath.Base(archivePath)
		if h, sz, err := modmeta.HashFileMD5(archivePath); err == nil {
			m.ArchiveHash = h
			m.ArchiveSize = sz
		}
	}

	// If this archive was just downloaded from Nexus, upgrade the record with
	// full provenance (so it becomes update-checkable) and drop the temp file.
	if prov, ok := a.takePendingNexus(archivePath); ok {
		m.Source = modmeta.SourceNexus
		m.GameDomain = prov.domain
		m.ModID = prov.modID
		m.FileID = prov.fileID
		if prov.version != "" {
			m.Version = prov.version
		}
		if prov.author != "" {
			m.Author = prov.author
		}
		if prov.category != "" {
			m.Category = prov.category
		}
		if name := nexusDisplayName(prov.name, prov.fileName); name != "" {
			m.Name = name
		}
		m.UpdatedAt = time.Now()
		_ = os.Remove(archivePath) // best-effort cleanup of the downloaded temp
	}

	_ = a.meta.Save(m)
}

// InstallProgress is the payload streamed to the UI during an install.
type InstallProgress struct {
	ID      string `json:"id"`    // job id (one in-flight operation)
	Title   string `json:"title"` // what's being installed/downloaded
	Phase   string `json:"phase"` // inspect | plan | extract | scan | download | done | idle
	Message string `json:"message"`
	Current int    `json:"current"`
	Total   int    `json:"total"`
}

// progressHandle is one in-flight operation's view of the job board. It throttles
// its own updates and owns its row's lifecycle (Emit/Set → Done/Clear).
type progressHandle struct {
	app       *App
	id        string
	title     string
	last      time.Time
	lastPhase string
}

// startProgress registers a new job row and returns its handle. Use the handle's
// Emit (a ProgressFunc) for fine-grained updates, Set for coarse phase changes,
// then Done on success or Clear on error/handoff.
func (a *App) startProgress(title string) *progressHandle {
	a.progressMu.Lock()
	a.jobSeq++
	id := fmt.Sprintf("job-%d", a.jobSeq)
	if a.jobs == nil {
		a.jobs = map[string]*InstallProgress{}
	}
	a.jobs[id] = &InstallProgress{ID: id, Title: title, Phase: "inspect"}
	a.jobOrder = append(a.jobOrder, id)
	a.progressMu.Unlock()
	a.emitJobs()
	return &progressHandle{app: a, id: id, title: title}
}

// Emit is a modinstall.ProgressFunc; throttled to ~30ms so a multi-thousand-file
// extract doesn't flood the webview, but never drops phase changes or 100%.
func (h *progressHandle) Emit(p modinstall.Progress) {
	now := time.Now()
	force := p.Phase != h.lastPhase || (p.Total > 0 && p.Current >= p.Total)
	if !force && now.Sub(h.last) < 30*time.Millisecond {
		return
	}
	h.last = now
	h.lastPhase = p.Phase
	h.app.updateJob(InstallProgress{ID: h.id, Title: h.title, Phase: p.Phase, Message: p.Message, Current: p.Current, Total: p.Total})
}

// Set pushes a coarse status (no current/total) — for download/migrate phases.
func (h *progressHandle) Set(phase, message string, current, total int) {
	h.lastPhase = phase
	h.app.updateJob(InstallProgress{ID: h.id, Title: h.title, Phase: phase, Message: message, Current: current, Total: total})
}

// Done marks the job complete; the row shows 100% briefly, then dismisses itself.
func (h *progressHandle) Done() {
	h.app.updateJob(InstallProgress{ID: h.id, Title: h.title, Phase: "done", Current: 1, Total: 1})
	h.app.removeJobAfter(h.id, 1300*time.Millisecond)
}

// Clear removes the job row immediately (error, or handoff to another pipeline).
func (h *progressHandle) Clear() { h.app.removeJob(h.id) }

func (a *App) updateJob(p InstallProgress) {
	a.progressMu.Lock()
	if j := a.jobs[p.ID]; j != nil {
		*j = p
	}
	a.progressMu.Unlock()
	a.emitJobs()
}

func (a *App) removeJob(id string) {
	a.progressMu.Lock()
	if _, ok := a.jobs[id]; ok {
		delete(a.jobs, id)
		for i, jid := range a.jobOrder {
			if jid == id {
				a.jobOrder = append(a.jobOrder[:i], a.jobOrder[i+1:]...)
				break
			}
		}
	}
	a.progressMu.Unlock()
	a.emitJobs()
}

func (a *App) removeJobAfter(id string, d time.Duration) {
	time.AfterFunc(d, func() { a.removeJob(id) })
}

// emitJobs pushes the full ordered set of active jobs to the UI.
func (a *App) emitJobs() {
	a.progressMu.Lock()
	list := make([]InstallProgress, 0, len(a.jobOrder))
	for _, id := range a.jobOrder {
		if j := a.jobs[id]; j != nil {
			list = append(list, *j)
		}
	}
	a.progressMu.Unlock()
	if a.ctx != nil {
		wailsruntime.EventsEmit(a.ctx, "install-progress", list)
	}
}

// --- SKSE setup ---

type SkseSetup struct {
	Installed        bool   `json:"installed"` // present in the managed store (any pack can enable it)
	Deployed         bool   `json:"deployed"`  // active/deployed for the CURRENT pack
	LoaderPath       string `json:"loaderPath"`
	Detected         bool   `json:"detected"`    // could read the game version
	GameVersion      string `json:"gameVersion"` // e.g. "1.6.1170.0"
	Branch           string `json:"branch"`      // "SE" | "AE"
	RecommendedBuild string `json:"recommendedBuild"`
	DownloadUrl      string `json:"downloadUrl"`
	Note             string `json:"note"`
	Error            string `json:"error,omitempty"`
}

type EnbSeriesSetup struct {
	Installed       bool     `json:"installed"`       // managed root item exists
	Deployed        bool     `json:"deployed"`        // managed item is active in the game root
	DirectInstalled bool     `json:"directInstalled"` // DLLs exist in game root outside our item
	GamePath        string   `json:"gamePath"`
	ItemName        string   `json:"itemName"`
	Version         string   `json:"version"`
	DownloadUrl     string   `json:"downloadUrl"`
	Files           []string `json:"files"`
	Note            string   `json:"note"`
	Error           string   `json:"error,omitempty"`
}

// GetSkseSetup reports whether SKSE is installed and, if not, which build the
// detected Skyrim version needs. Used to drive the in-app SKSE installer.
func (a *App) GetSkseSetup() SkseSetup {
	a.mu.Lock()
	gamePath := a.cfg.GamePath
	storeLoader := filepath.Join(a.rootStoreDirLocked(), skse.RootItemID, skse.LoaderName)
	a.mu.Unlock()

	s := SkseSetup{
		LoaderPath: skse.LoaderPath(gamePath),
		// Installed = the managed store has SKSE (toggle it per pack). Deployed =
		// it's actually active in the game folder for the current pack. A new
		// install that pre-dates the managed store still counts as installed.
		Installed: fileExists(storeLoader) || skse.IsInstalled(gamePath),
		Deployed:  skse.IsInstalled(gamePath),
	}
	ver, err := skse.DetectRuntimeVersion(gamePath)
	if err != nil {
		s.Error = err.Error()
		return s
	}
	s.Detected = true
	s.GameVersion = ver

	rel, err := skse.Resolve(ver)
	if err != nil {
		s.Error = err.Error()
		return s
	}
	s.Branch = rel.Branch
	s.RecommendedBuild = rel.Build
	s.DownloadUrl = rel.URL
	s.Note = rel.Note
	return s
}

// InstallSkse downloads the matching SKSE build and extracts it into the game
// folder, then points the config at the installed loader. One click, no website.
func (a *App) InstallSkse() error {
	a.mu.Lock()
	gamePath := a.cfg.GamePath
	rootDir := a.rootStoreDirLocked()
	a.mu.Unlock()

	if gamePath == "" || !fileExists(filepath.Join(gamePath, "SkyrimSE.exe")) {
		return fmt.Errorf("set a valid game path (the folder with SkyrimSE.exe) in Settings first")
	}

	ver, err := skse.DetectRuntimeVersion(gamePath)
	if err != nil {
		return err
	}
	rel, err := skse.Resolve(ver)
	if err != nil {
		return err
	}

	dlDir := filepath.Join(os.TempDir(), "SkyrimModLoader-skse")
	archive, err := skse.Download(rel.URL, dlDir)
	if err != nil {
		return fmt.Errorf("download SKSE %s: %w", rel.Build, err)
	}
	defer os.Remove(archive)

	// Install SKSE's game-root files into the managed store (toggled per pack)
	// and its Data\ scripts straight into the real Data folder (shared, inert
	// without the loader). reconcileRoot then deploys the loader for this pack.
	storeDir := filepath.Join(rootDir, skse.RootItemID)
	if err := os.RemoveAll(storeDir); err != nil {
		return fmt.Errorf("clear old SKSE store: %w", err)
	}
	if err := skse.InstallSplit(archive, storeDir, gamePath); err != nil {
		return fmt.Errorf("install SKSE: %w", err)
	}

	a.rescan()

	a.mu.Lock()
	a.cfg.SkseExe = skse.LoaderPath(gamePath)
	if a.store != nil {
		_ = a.store.SaveConfig(a.cfg)
	}
	a.enableRootModLocked(skse.RootItemID)
	a.saveProfileLocked()
	a.mu.Unlock()

	return a.reconcileRoot()
}

// enableRootModLocked turns on the given root-mod id in the active profile,
// appending it if it isn't tracked yet. Caller must hold a.mu.
func (a *App) enableRootModLocked(id string) {
	for i := range a.profile.RootMods {
		if a.profile.RootMods[i].ID == id {
			a.profile.RootMods[i].Enabled = true
			return
		}
	}
	a.profile.RootMods = append(a.profile.RootMods, store.ModState{ID: id, Enabled: true})
}

func (a *App) GetEnbSeriesSetup() EnbSeriesSetup {
	a.mu.Lock()
	gamePath := a.cfg.GamePath
	itemDir := filepath.Join(a.rootStoreDirLocked(), enb.ItemID)
	a.mu.Unlock()

	s := EnbSeriesSetup{
		Installed: enb.IsInstalled(itemDir),
		GamePath:  gamePath,
		ItemName:  enb.ItemID,
		Files:     append([]string(nil), enb.LibraryFiles...),
	}
	if gamePath != "" {
		s.DirectInstalled = enb.IsInstalled(gamePath)
		for _, df := range rootmods.LoadManifest(gamePath).Deployed {
			if df.Owner == enb.ItemID {
				s.Deployed = true
				break
			}
		}
	}

	rel, err := enb.Resolve()
	if err != nil {
		s.Error = err.Error()
		return s
	}
	s.Version = rel.Version
	s.DownloadUrl = rel.URL
	s.Note = rel.Note
	return s
}

// InstallEnbSeries installs the official ENBSeries wrapper DLLs as a managed
// game-root item, then enables/deploys that item for the active profile.
func (a *App) InstallEnbSeries() error {
	a.mu.Lock()
	gamePath := a.cfg.GamePath
	rootDir := a.rootStoreDirLocked()
	a.mu.Unlock()

	if gamePath == "" || !fileExists(filepath.Join(gamePath, "SkyrimSE.exe")) {
		return fmt.Errorf("set a valid game path (the folder with SkyrimSE.exe) in Settings first")
	}

	rel, err := enb.Resolve()
	if err != nil {
		return err
	}
	dlDir := filepath.Join(os.TempDir(), "SkyrimModLoader-enbseries")
	archive, err := enb.Download(rel.URL, dlDir)
	if err != nil {
		return fmt.Errorf("download ENBSeries %s: %w", rel.Version, err)
	}
	defer os.Remove(archive)

	itemDir := filepath.Join(rootDir, enb.ItemID)
	if err := enb.Install(archive, itemDir); err != nil {
		return fmt.Errorf("install ENBSeries: %w", err)
	}

	a.rescan()

	a.mu.Lock()
	a.enableRootModLocked(enb.ItemID)
	a.saveProfileLocked()
	a.mu.Unlock()

	return a.reconcileRoot()
}

// OpenURL opens a link in the user's default browser (fallback "download page"
// link for the SKSE installer).
func (a *App) OpenURL(url string) {
	wailsruntime.BrowserOpenURL(a.ctx, url)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// copyFile copies src to dst, overwriting dst. Used to stage the SKSE plugin.
func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
}

// moveFile relocates src to dst (creating dst's parent), preferring a rename and
// falling back to copy+remove across volumes.
func moveFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if err := copyFile(src, dst); err != nil {
		return err
	}
	return os.Remove(src)
}

// writeFileAtomic writes data to path via a temp file + rename, so a crash mid-write
// can never leave a half-written config. The temp lives in the same directory as the
// target so the rename stays on one volume.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
