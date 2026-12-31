export interface Mod {
  id: string
  name: string
  enabled: boolean
  priority: number // 0 = highest priority (wins conflicts)
  path: string
  fileCount: number
  conflictCount: number
  // Provenance/update surface (from the metadata store; absent when unknown)
  source?: 'nexus' | 'local'
  version?: string
  modId?: number
  category?: string // Nexus category name, if known
  updateAvailable: boolean
  fomod?: boolean // installed via a FOMOD installer (so it can be reconfigured)
}

// Returned by BeginReconfigure: the staged archive + its FOMOD options to drive
// an in-place reconfigure wizard, plus the mod's current selection to pre-seed.
export interface ReconfigurePlan {
  archivePath: string
  fomod: FomodConfig
  currentSelection?: string[]
}

// One row of the Load Order tab (matches Go LoadOrderEntry). Master status comes
// from the plugin's TES4 header flag, not its extension.
export interface LoadOrderEntry {
  name: string
  isMaster: boolean // ESM/ESL flagged, or .esm/.esl
  isLight: boolean  // ESL light master
  locked: boolean   // official base master (Skyrim.esm, …) — pinned at top
  missing?: string[] // required masters not installed/active (engine will drop it)
}

// A required mod/master the load order needs but doesn't have (matches Go MissingMod).
export interface MissingMod {
  name: string        // the missing file/plugin
  neededBy: string[]  // plugins that need it
  detail?: string     // masterlist blurb, if any
  url?: string        // direct Nexus URL, if the masterlist names one
}

// Outcome of an in-app LOOT sort (matches Go SortResult).
export interface SortResult {
  count: number
  messages: string[]
  missing: MissingMod[]
}

// Per-mod provenance + install record (matches Go modmeta.Meta).
export interface ModMeta {
  id: string
  name: string
  source: 'nexus' | 'local'
  gameDomain?: string
  modId?: number
  fileId?: number
  version?: string
  author?: string
  category?: string
  archiveName?: string
  archiveHash?: { algo: string; value: string }
  archiveSize?: number
  fomodSelection?: string[]
  installedAt: string
  updatedAt?: string
  latestFileId?: number
  latestVersion?: string
  checkedAt?: string
  endorsed?: boolean
}

export interface ConflictFile {
  virtualPath: string // e.g. "textures\landscape\dirt01.dds"
  winnerMod: string   // mod ID that wins (highest priority / lowest index)
  loserMods: string[] // mod IDs that are overridden
}

export interface Profile {
  id: string
  name: string
  isActive: boolean
  lastMode: string      // "player" | "dev" ("" => player)
  hasBackground: boolean
  modsEnabled: number
}

// --- Pack version history (VCS) ---

export interface CommitInfo {
  hash: string
  parent: string
  message: string
  time: string // RFC3339
}

export interface CompChange {
  kind: string   // "mod" | "root"
  id: string
  change: string // added | removed | content | enabled | disabled | moved
}

export interface DiffResult {
  components: CompChange[]
  pluginsChanged: boolean
  backgroundChanged: boolean
}

export interface PackCommitResult {
  committed: boolean
  hash?: string
  message?: string
}

export interface BranchInfo {
  name: string
  hash: string
  current: boolean
}

export interface PackVcsState {
  head: string
  branch: string    // "" when detached
  detached: boolean
  branches: BranchInfo[]
}

export interface MergeResult {
  target: string
  hash: string
  fastForward: boolean
  alreadyMerged: boolean
}

export type ViewMode = 'player' | 'dev'

export type VfsState = 'stopped' | 'ready' | 'active' | 'error'

export interface VfsStatus {
  state: VfsState
  injectedPids: number[]
  errorMessage?: string
  scanError?: string
  injectionMode: 'skse' | 'inject'
  pluginStaged: boolean
}

export interface InjectionLog {
  logPath: string
  exists: boolean
  attached: boolean
  pid: number
  processPath: string
  mapLoaded: boolean
  hooksInstalled: boolean
  ready: boolean
  detached: boolean
  redirectCount: number
  recentRedirects: string[] | null
}

export interface AppConfig {
  gamePath: string
  modsDir: string
  skseExe: string
  profilesDir: string
  vfsLogFull: boolean
  nexusApiKey: string
}

export interface NexusStatus {
  hasKey: boolean
  valid: boolean
  userName?: string
  isPremium: boolean
  error?: string
}

export interface NxmHandlerStatus {
  registered: boolean
  executable: string
  command: string
  forwardAddress: string
  logPath: string
  error?: string
}

// --- Game settings (INI editor) ---

export interface SettingOption {
  label: string
  value: string
}

export interface GameSetting {
  id: string
  label: string
  help?: string
  group: string
  type: 'bool' | 'int' | 'float' | 'enum'
  value: string
  default: string
  unit?: string
  options?: SettingOption[]
  min?: number
  max?: number
}

export interface GameIniFiles {
  skyrim: string
  prefs: string
}

// --- Mod installation (drag & drop) ---

// A flag name/value pair: a flag an option sets, or a required value in a dep.
export interface FlagRule {
  name: string
  value: string
}

// A flag-dependency expression evaluated against the current flag state.
export interface DepExpr {
  operator: string // "And" | "Or"
  flags: FlagRule[]
}

// One conditional-type rule: when deps hold, the option's type becomes `type`.
export interface TypePattern {
  deps: DepExpr
  type: string
}

export interface FomodPlugin {
  id: string
  name: string
  description: string
  image?: string // resolved archive entry for the preview image
  typeName: string // static/initial type: Required | Recommended | Optional | NotUsable | CouldBeUsable
  defaultType?: string // dependencyType default, when conditionally typed
  typePatterns?: TypePattern[] // conditional type overrides (first match wins)
  setFlags?: FlagRule[] // condition flags this option sets when selected
}

export interface FomodGroup {
  name: string
  type: string // SelectExactlyOne | SelectAtMostOne | SelectAtLeastOne | SelectAny | SelectAll
  plugins: FomodPlugin[]
}

export interface FomodStep {
  name: string
  groups: FomodGroup[]
  visible?: DepExpr // when set, the step shows only if this evaluates true
}

export interface FomodConfig {
  moduleName: string
  moduleImage?: string // resolved archive entry for the header image
  steps: FomodStep[]
}

export interface Inspection {
  kind: 'simple' | 'fomod'
  suggestedId: string
  fomod?: FomodConfig
}

// One archive found in a downloads folder by the batch installer (temporary tool).
export interface StagedMod {
  path: string
  file: string
  name: string
  kind: 'simple' | 'fomod' | ''
  installed: boolean
  steps: number
  defaultSel: string[]
  err?: string
}

export interface DropResult {
  kind: 'installed' | 'fomod' | 'root'
  modName?: string
  path?: string
  fomod?: FomodConfig
}

// --- Game-root mods (ENB / ReShade / preloaders) ---

export interface RootMod {
  id: string
  name: string
  enabled: boolean
  fileCount: number
  /** Deprecated: entry that can't be toggled/deleted. SKSE is now toggleable. */
  locked?: boolean
  /** Required infra (SKSE) — pinned to the top and badged, but still toggleable. */
  system?: boolean
}

export interface RootFileEntry {
  name: string
  class: 'managed' | 'vanilla' | 'foreign'
  owner?: string
  isDir: boolean
}

export interface InstallProgress {
  id: string // job id — one in-flight operation
  title: string
  phase: 'inspect' | 'plan' | 'extract' | 'scan' | 'download' | 'migrate' | 'write' | 'done' | 'idle' | ''
  message: string
  current: number
  total: number
}

export interface SkseSetup {
  installed: boolean
  /** Active/deployed for the current pack (vs. merely present in the store). */
  deployed?: boolean
  loaderPath: string
  detected: boolean
  gameVersion: string
  branch: string // "SE" | "AE"
  recommendedBuild: string
  downloadUrl: string
  note: string
  error?: string
}

export interface Tool {
  id: string
  name: string
  kind: string
  exe: string
  args: string
  workingDir: string
  useVfs: boolean
  /** Computed: the executable no longer exists on disk. */
  missing?: boolean
}

export interface GenOutput {
  name: string
  path: string
}

export interface OverwriteInfo {
  path: string
  linkPath: string
  genOutputs: GenOutput[]
  fileCount: number
  empty: boolean
}

export interface InstallableTool {
  kind: string
  name: string
  source: 'github' | 'nexus'
  installed: boolean
  toolId?: string
  exe?: string
  useVfs: boolean
  nexusPage?: string
}

export interface EnbSeriesSetup {
  installed: boolean
  deployed: boolean
  directInstalled: boolean
  gamePath: string
  itemName: string
  version: string
  downloadUrl: string
  files: string[]
  note: string
  error?: string
}
