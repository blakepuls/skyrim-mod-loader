/**
 * Thin wrapper around Wails auto-generated bindings.
 * When running in the Wails webview the real bindings are available at
 * window.go.main.App.*  (generated into wailsjs/ by `wails dev`).
 * Until those bindings exist, we shim with the window.go namespace check.
 */

import type { AppConfig, CommitInfo, ConflictFile, DiffResult, DropResult, EnbSeriesSetup, GameIniFiles, GameSetting, InjectionLog, InstallableTool, InstallProgress, Inspection, LoadOrderEntry, MergeResult, Mod, ModMeta, NexusStatus, NxmHandlerStatus, OverwriteInfo, PackCommitResult, PackVcsState, Profile, ReconfigurePlan, RootFileEntry, RootMod, SkseSetup, SortResult, StagedMod, Tool, VfsStatus } from '../types'

// eslint-disable-next-line @typescript-eslint/no-explicit-any
const go = (window as any)?.go?.main?.App

function call<T>(method: string, ...args: unknown[]): Promise<T> {
  if (go?.[method]) {
    return go[method](...args)
  }
  return Promise.reject(new Error(`Backend not available: ${method}`))
}

// --- Mod management ---

export function getMods(): Promise<Mod[]> {
  return call('GetMods')
}

export function setModEnabled(id: string, enabled: boolean): Promise<void> {
  return call('SetModEnabled', id, enabled)
}

export function reorderMods(ids: string[]): Promise<void> {
  return call('ReorderMods', ids)
}

export function scanMods(): Promise<void> {
  return call('ScanMods')
}

export function deleteMod(id: string): Promise<void> {
  return call('DeleteMod', id)
}

export function getModMeta(id: string): Promise<ModMeta> {
  return call('GetModMeta', id)
}

// --- Game-root mods (ENB / ReShade / preloaders) ---

export function getRootMods(): Promise<RootMod[]> {
  return call('GetRootMods')
}

export function setRootModEnabled(id: string, enabled: boolean): Promise<void> {
  return call('SetRootModEnabled', id, enabled)
}

export function restoreVanillaRoot(): Promise<void> {
  return call('RestoreVanillaRoot')
}

export function scanGameRoot(): Promise<RootFileEntry[]> {
  return call('ScanGameRoot')
}

export function installRootArchive(path: string): Promise<string> {
  return call('InstallRootArchive', path)
}

// Open a file picker and install the chosen archive straight into Game Root,
// bypassing the drop heuristic. Resolves to the installed name, or '' if
// cancelled.
export function browseForRootMod(): Promise<string> {
  return call('BrowseForRootMod')
}

// --- Conflicts ---

export function getConflictsForMod(modId: string): Promise<ConflictFile[]> {
  return call('GetConflictsForMod', modId)
}

export function getAllConflicts(): Promise<ConflictFile[]> {
  return call('GetAllConflicts')
}

// --- Load order ---

export function getLoadOrder(): Promise<LoadOrderEntry[]> {
  return call<LoadOrderEntry[] | null>('GetLoadOrder').then(r => r ?? [])
}

export function setLoadOrder(plugins: string[]): Promise<void> {
  return call('SetLoadOrder', plugins)
}

// Adopt the order LOOT just wrote to the game's Plugins.txt as this pack's load
// order. Resolves to the number of plugins imported.
export function importLoadOrderFromLOOT(): Promise<number> {
  return call('ImportLoadOrderFromLOOT')
}

// Sort the active plugin set with the embedded LOOT engine (libloot) using the
// community masterlist, and adopt the result — the in-app "Sort" button.
export function sortLoadOrder(): Promise<SortResult> {
  return call<SortResult>('SortLoadOrder').then(r => ({
    count: r?.count ?? 0,
    messages: r?.messages ?? [],
    missing: r?.missing ?? [],
  }))
}

// --- Profiles ---

export function getProfiles(): Promise<Profile[]> {
  return call('GetProfiles')
}

export function createProfile(name: string, blank = true): Promise<Profile> {
  return call('CreateProfile', name, blank)
}

export function switchProfile(id: string): Promise<void> {
  return call('SwitchProfile', id)
}

export function deleteProfile(id: string): Promise<void> {
  return call('DeleteProfile', id)
}

export function setViewMode(mode: 'player' | 'dev'): Promise<void> {
  return call('SetViewMode', mode)
}

// Opens a file picker so the user can set the pack's background image.
// Resolves true if an image was chosen, false if cancelled.
export function setProfileBackground(id: string): Promise<boolean> {
  return call('SetProfileBackground', id)
}

// Returns the pack's background as a data URL, or "" if none is set.
export function getProfileBackground(id: string): Promise<string> {
  return call('GetProfileBackground', id)
}

// --- VFS lifecycle ---

export function getVfsStatus(): Promise<VfsStatus> {
  return call('GetVfsStatus')
}

export function deployVfs(): Promise<void> {
  return call('DeployVfs')
}

export function stopVfs(): Promise<void> {
  return call('StopVfs')
}

export function launchSkyrim(): Promise<void> {
  return call('LaunchSkyrim')
}

export function closeGame(): Promise<void> {
  return call('CloseGame')
}

export function getInjectionLog(): Promise<InjectionLog> {
  return call('GetInjectionLog')
}

// --- External tools (LOOT, xEdit, DynDOLOD, …) ---

export function getTools(): Promise<Tool[]> {
  return call('GetTools')
}

export function detectTools(): Promise<Tool[]> {
  return call('DetectTools')
}

export function saveTool(tool: Tool): Promise<Tool> {
  return call('SaveTool', tool)
}

export function deleteTool(id: string): Promise<void> {
  return call('DeleteTool', id)
}

export function launchTool(id: string): Promise<void> {
  return call('LaunchTool', id)
}

export function browseForToolExe(): Promise<string> {
  return call('BrowseForToolExe')
}

// --- One-click tool installers (LOOT, xEdit, DynDOLOD, …) ---

export function getInstallableTools(): Promise<InstallableTool[]> {
  return call('GetInstallableTools')
}

export function installTool(kind: string): Promise<void> {
  return call('InstallTool', kind)
}

export function openToolNexusPage(kind: string): Promise<void> {
  return call('OpenToolNexusPage', kind)
}

// (Re)generate an MO2-compatible instance describing this pack's mods + priority
// and return its path, for pointing MO2-aware tools (PGPatcher conflict
// resolution, DynDOLOD) at your real load order. No files are copied.
export function generateMO2Instance(): Promise<string> {
  return call('GenerateMO2Instance')
}

// --- Overwrite (captured tool/game writes) ---

export function getOverwriteInfo(): Promise<OverwriteInfo> {
  return call('GetOverwriteInfo')
}

export function openOverwriteFolder(): Promise<void> {
  return call('OpenOverwriteFolder')
}

export function openToolOutputLink(): Promise<void> {
  return call('OpenToolOutputLink')
}

export function clearOverwrite(): Promise<void> {
  return call('ClearOverwrite')
}

export function convertOverwriteToMod(name: string): Promise<void> {
  return call('ConvertOverwriteToMod', name)
}

// --- Game settings (INI editor) ---

export function getGameIniFiles(): Promise<GameIniFiles> {
  return call('GetGameIniFiles')
}

export function readGameSettings(files: GameIniFiles): Promise<GameSetting[]> {
  return call('ReadGameSettings', files)
}

export function applyGameSettings(files: GameIniFiles, values: Record<string, string>): Promise<GameIniFiles> {
  return call('ApplyGameSettings', files, values)
}

export function saveGameIniFiles(files: GameIniFiles): Promise<void> {
  return call('SaveGameIniFiles', files)
}

// --- Config ---

export function getConfig(): Promise<AppConfig> {
  return call('GetConfig')
}

export function saveConfig(cfg: AppConfig): Promise<void> {
  return call('SaveConfig', cfg)
}

export function detectGamePath(): Promise<string> {
  return call('DetectGamePath')
}

// The active instance folder (the relocatable, MO2-layout root holding mods,
// profiles, INIs, overwrite, and version history).
export function getInstancePath(): Promise<string> {
  return call('GetInstancePath')
}

// Open a folder picker and move the whole instance there. Progress streams over
// the install-progress channel. Resolves to the new path, or '' if cancelled.
// The original instance is left in place for the user to delete after verifying.
export function moveInstance(): Promise<string> {
  return call('MoveInstance')
}

// --- SKSE setup ---

export function getSkseSetup(): Promise<SkseSetup> {
  return call('GetSkseSetup')
}

export function installSkse(): Promise<void> {
  return call('InstallSkse')
}

export function getEnbSeriesSetup(): Promise<EnbSeriesSetup> {
  return call('GetEnbSeriesSetup')
}

export function installEnbSeries(): Promise<void> {
  return call('InstallEnbSeries')
}

export function openURL(url: string): Promise<void> {
  return call('OpenURL', url)
}

// --- Nexus integration ---

export function validateNexusKey(): Promise<NexusStatus> {
  return call('ValidateNexusKey')
}

export function nxmHandlerRegistered(): Promise<boolean> {
  return call('NxmHandlerRegistered')
}

export function nxmHandlerStatus(): Promise<NxmHandlerStatus> {
  return call('NxmHandlerStatus')
}

export function registerNxmHandler(): Promise<void> {
  return call('RegisterNXMHandler')
}

export function checkUpdates(): Promise<number> {
  return call('CheckUpdates')
}

export function backfillMetadata(): Promise<number> {
  return call('BackfillMetadata')
}

export function updateMod(id: string): Promise<void> {
  return call('UpdateMod', id)
}

export function reinstallMod(id: string): Promise<void> {
  return call('ReinstallMod', id)
}

// Re-download a mod's current file and return its FOMOD options so the wizard
// can reopen for an in-place reconfigure. Finish with applyReconfigure or
// discardReconfigure.
export function beginReconfigure(id: string): Promise<ReconfigurePlan> {
  return call('BeginReconfigure', id)
}

export function applyReconfigure(id: string, archivePath: string, selectedIds: string[]): Promise<void> {
  return call('ApplyReconfigure', id, archivePath, selectedIds)
}

export function discardReconfigure(archivePath: string): Promise<void> {
  return call('DiscardReconfigure', archivePath)
}

export function openModPage(id: string): Promise<void> {
  return call('OpenModPage', id)
}

// First-launch nxm:// link (the app was opened by clicking a download); kicks
// off the install and returns the link if there was one.
export function consumeStartupNxm(): Promise<string> {
  return call('ConsumeStartupNXM')
}

// The active set of in-flight install/download jobs (for listener-attach recovery).
export function currentInstallJobs(): Promise<InstallProgress[]> {
  return call('CurrentInstallJobs')
}

// Fired when a downloaded Nexus archive is ready to run through the install
// pipeline; the payload is the local archive path.
export function onNxmInstall(cb: (path: string) => void): () => void {
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const rt = (window as any)?.runtime
  if (rt?.EventsOn) {
    rt.EventsOn('nxm-install', cb)
    return () => rt.EventsOff?.('nxm-install')
  }
  return () => {}
}

// Fired when a Nexus download/resolve fails; payload is a human-readable message.
export function onNxmError(cb: (msg: string) => void): () => void {
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const rt = (window as any)?.runtime
  if (rt?.EventsOn) {
    rt.EventsOn('nxm-error', cb)
    return () => rt.EventsOff?.('nxm-error')
  }
  return () => {}
}

// --- Modpack export / import (.smlpack) ---

export function exportPack(): Promise<string> {
  return call('ExportPack')
}

export function importPack(): Promise<string> {
  return call('ImportPack')
}

// --- Pack version history (VCS) ---

export function commitPack(message: string): Promise<PackCommitResult> {
  return call('CommitPack', message)
}

export function getPackHistory(): Promise<CommitInfo[]> {
  return call<CommitInfo[] | null>('GetPackHistory').then(r => r ?? [])
}

export function getPackHead(): Promise<string> {
  return call('GetPackHead')
}

export function diffCommit(hash: string): Promise<DiffResult> {
  return call<DiffResult>('DiffCommit', hash).then(d => ({
    components: d?.components ?? [],
    pluginsChanged: d?.pluginsChanged ?? false,
    backgroundChanged: d?.backgroundChanged ?? false,
  }))
}

export function revertToCommit(hash: string): Promise<void> {
  return call('RevertToCommit', hash)
}

// Append-only "go back": records the old state as a new checkpoint on the current
// branch (never detaches HEAD, never loses forward history).
export function restoreCommit(hash: string): Promise<void> {
  return call('RestoreCommit', hash)
}

export function sharedRevertWarning(ref: string): Promise<string[]> {
  return call<string[] | null>('SharedRevertWarning', ref).then(r => r ?? [])
}

export function getPackStatusCount(): Promise<number> {
  return call<number>('GetPackStatusCount').then(n => n ?? 0)
}

export function getPackStatus(): Promise<DiffResult> {
  return call<DiffResult>('GetPackStatus').then(d => ({
    components: d?.components ?? [],
    pluginsChanged: d?.pluginsChanged ?? false,
    backgroundChanged: d?.backgroundChanged ?? false,
  }))
}

export function getPackVcsState(): Promise<PackVcsState> {
  return call<PackVcsState>('GetPackVcsState').then(s => ({
    head: s?.head ?? '',
    branch: s?.branch ?? '',
    detached: s?.detached ?? false,
    branches: s?.branches ?? [],
  }))
}

export function createBranch(name: string): Promise<void> {
  return call('CreateBranch', name)
}

// fromRef "" branches at the current HEAD; a commit hash branches at that commit and
// switches to it — without the detached-HEAD round-trip.
export function createBranchFrom(name: string, fromRef: string): Promise<void> {
  return call('CreateBranchFrom', name, fromRef)
}

export function deleteBranch(name: string): Promise<void> {
  return call('DeleteBranch', name)
}

export function checkout(ref: string): Promise<void> {
  return call('Checkout', ref)
}

export function mergeBranch(targetBranch: string, sourceRef: string): Promise<MergeResult> {
  return call('MergeBranch', targetBranch, sourceRef)
}

// --- Mod installation (drag & drop) ---

export function inspectArchive(path: string): Promise<Inspection> {
  return call('InspectArchive', path)
}

// Batch installer (temporary tool): list + classify the archives in a folder.
export function scanStagedDir(dir: string): Promise<StagedMod[]> {
  return call<StagedMod[] | null>('ScanStagedDir', dir).then(r => r ?? [])
}

export function installSimpleArchive(path: string): Promise<string> {
  return call('InstallSimpleArchive', path)
}

export function installFomodArchive(path: string, selectedIds: string[]): Promise<string> {
  return call('InstallFomodArchive', path, selectedIds)
}

// Fetch a FOMOD preview image (resolved archive entry) as a base64 data URI.
export function getFomodImage(path: string, entry: string): Promise<string> {
  return call('GetFomodImage', path, entry)
}

// Fetch many FOMOD preview images in one pass, keyed by archive entry. Batching
// decompresses a solid archive once for the whole set instead of once per image.
export function getFomodImages(path: string, entries: string[]): Promise<Record<string, string>> {
  return call<Record<string, string> | null>('GetFomodImages', path, entries).then(m => m ?? {})
}

export function processDrop(path: string): Promise<DropResult> {
  return call('ProcessDrop', path)
}

// Subscribe to install-progress events: the full set of in-flight jobs, streamed
// whenever any job changes. An empty array means nothing is running.
export function onInstallJobs(cb: (jobs: InstallProgress[]) => void): () => void {
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const rt = (window as any)?.runtime
  if (rt?.EventsOn) {
    rt.EventsOn('install-progress', cb)
    return () => rt.EventsOff?.('install-progress')
  }
  return () => {}
}

// Register Wails' JS file-drop handler. This is what attaches the DOM listeners
// that stop WebView2 from just opening the dropped file. Passing
// useDropTarget=false makes the entire window accept drops (no CSS marker
// needed). Returns an unsubscribe function.
export function registerFileDrop(cb: (paths: string[]) => void): () => void {
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const rt = (window as any)?.runtime
  if (rt?.OnFileDrop) {
    rt.OnFileDrop((_x: number, _y: number, paths: string[]) => cb(paths), false)
    return () => rt.OnFileDropOff?.()
  }
  return () => {}
}
