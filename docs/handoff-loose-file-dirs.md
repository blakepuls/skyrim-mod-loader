# Handoff: loose-file directories, the SMIM fix, and VFS telemetry

This follows `handoff-early-injection.md`. Early injection (born-hooked via
`DetourCreateProcessWithDllEx`) and the `[Archive]` INI tweak landed and work.
This doc covers the *last* layer that made loose meshes/textures (SMIM) load, the
debug telemetry that proved it, and the mod-loading techniques still unhandled.

## The SMIM bug: loose directories must appear to exist

Even with early injection + `bInvalidateOlderFiles=1` + `sResourceDataDirsFinal=`,
SMIM still didn't load. Diagnosis from the hook's own probe log:

- The engine's first move is `NtQueryFullAttributesFile` on the **directories**
  `Data\meshes\` and `Data\textures\` — "does a loose meshes/textures folder
  exist?" The vanilla Steam `Data` ships only BSAs, so those folders physically
  don't exist → the check failed → the engine **globally disabled loose
  mesh/texture loading** and read everything from BSA.
- Proof: thousands of loose `.hkt` probes (the Havok subsystem probes files
  directly) but **zero `.nif`/`.dds` probes** — the engine never even asked.
- SkyUI worked because it's a single `.bsa` at the Data root (a file we already
  redirected); it never hit a directory gate.

**Fix:** make virtual directories report as existing by resolving them to a real
backing mod dir.
- `SharedMap::ResolveDir(relPath)` returns the highest-priority mod dir that
  provides `relPath` (e.g. `Data\meshes` → `…\SMIM…\meshes`).
- Existence checks: `hook_query.cpp` `TryRedirectAttr` falls back to `ResolveDir`
  when the path isn't a mapped file.
- Directory opens: `hook_file.cpp` `Hook_NtCreateFile`/`Hook_NtOpenFile` retry a
  failed dir open against the backing dir, then track the handle under the
  **virtual** relPath so `dir_enumerator` still merges all mods.

Result: `Data\meshes` reports "exists" → engine enables loose loading → probes
individual `.nif`/`.dds` → those hit the existing file redirect. SMIM visible.

Nothing is copied into `Data`; this is all in-memory redirection. The only real
disk writes remain `Skyrim.ini` (`[Archive]`, backed up to `.pre-vfs.bak`) and
`plugins.txt` (backed up). Vanilla BSAs/assets are untouched.

## VFS telemetry (the Activity feed)

The hook writes `%TEMP%\vfs-hook.log`; the app parses it (`internal/vfs/hooklog.go`)
and renders it live (`frontend/src/components/ActivityFeed.tsx`).

Log line format (greppable; aggregate, don't read line-by-line):
```
[probe] create hit  meshes\clutter\barrel01.nif -> C:\...\SMIM...\meshes\clutter\barrel01.nif
[probe] qfull  miss meshes\clutter\unmodded.nif
[probe] dir-open redirect meshes\ -> C:\...\SMIM...\meshes
```
`hit` / `dir-open redirect` = a real redirect into the mod store; `miss` = the
game falling through to vanilla BSAs.

### Log level toggle (per launch)

Controlled by the **VFS_LOG_FULL** env var, set by the launcher and inherited by
the game (through the SKSE loader if present). Driven from config
(`store.Config.LogFull` → `AppConfig.VfsLogFull`) via the "Relevant only / Full
depth" toggle in the Activity feed header. It applies on the **next launch**
(the DLL reads it once at init).

- **Relevant only (default):** redirects + dir redirects, plus misses only in
  directories a mod actually contributes to (`SharedMap::IsModdedTopDir`). Keeps
  the feed digestible — "not all of Skyrim."
- **Full depth:** every Data-relative access. Loud; multi-MB logs and possible
  minor stutter (flush-per-line). For deep debugging a specific missing file.

## Plugin load order: the master-flag fix (2026-06-14)

**Symptom:** Realistic Water Two (no water change) and Alternate Start - Live
Another Life (vanilla cart-ride, not the Mara cell) silently did nothing, while
SkyUI / SMIM / Point The Way worked. The two broken mods are exactly the ones
that require **USSEP** as a master. The engine silently drops a plugin whose
required masters aren't active *and* ordered before it.

**Root cause (confirmed by dumping every plugin's TES4 header):** USSEP ships as
`unofficial skyrim special edition patch.esp` — a `.esp` **extension** but with
the **ESM master flag (0x1) set** in its TES4 header. The old `loadOrderLocked`
decided "is this a master?" purely from the file extension, so USSEP was sorted
into the normal-plugin bucket *alphabetically* ("u…"), landing **after** LAL
("a…"), RealisticWaterTwo ("r…"), Point The Way ("p…"). Result: every plugin that
lists USSEP as a master loaded before it → engine dropped them.

Master lists that pin this down (from `head -c 2000 <plugin> | strings`):
- LAL masters: Skyrim/Update/Dawnguard/HearthFires/Dragonborn, the AE Creation
  Club masters (`ccbgssse001-fish.esm`, `ccqdrsse001-survivalmode.esl`,
  `ccbgssse037-curios.esl`, `ccbgssse025-advdsgs.esm`, `_ResourcePack.esl`), **and
  `unofficial skyrim special edition patch.esp`**.
- RW2 masters: the base masters **+ `RealisticWaterTwo - Resources.esm`** (its own
  `.esm`, shipped in the same mod).
- All required CC masters already exist in vanilla `Data` (full AE install, 80
  plugins) and were already being written active — the only thing wrong was order.

**Fix:**
- New `internal/plugins/tes4.go` parses the TES4 header: `IsMaster` = ESM flag
  (0x1) **or** ESL/light flag (0x200) **or** `.esm`/`.esl` extension; `Masters` =
  the MAST subrecord filenames. Degrades to extension-based on any parse error so
  a plugin is never dropped.
- `app.go` `loadOrderLocked` now: (1) official base masters in canonical order,
  (2) all other masters (USSEP, CC content, mod `.esm`/`.esl`), (3) normal
  plugins — saved order then alphabetical within each bucket — then a greedy
  stable topological pass (`stabilizeByMasters`) guarantees every plugin sits
  after all of its *present* masters. Absent masters don't block (engine drops
  those anyway); cycles fall back to base order.
- `availablePluginsLocked` → `availablePluginPathsLocked` (now yields absolute
  paths so the header can be read).

**Verified:** ran the real ordering over the live `Data` + mod store — USSEP (and
RealisticWaterTwo - Resources.esm) land in the master block before their
dependents; an automated "every master precedes its dependents" check passes with
zero violations. Unit tests: `internal/plugins/tes4_test.go` (flag/MAST parsing,
ESM-flagged `.esp`, ESL flag, extension fallback) and `loadorder_test.go`
(`stabilizeByMasters` ordering, cycles, absent masters). **Still needs the
in-game smoke test** (New Game → Mara cell; RW2 water at Riverwood) — that
requires launching, which the agent can't do.

### The deeper blocker: directory enumeration used an unhooked syscall (2026-06-14)

After the master-order fix the two mods *still* did nothing. Diagnosis from the
hook's own `%TEMP%\vfs-hook.log` (full depth):
- The engine **never references a mod `.esp`/`.esm` by name** — no `create`,
  `open`, `qattr`, or `qfull` probe for `unofficial…patch.esp`, `…LAL.esp`,
  `RealisticWaterTwo.esp`, etc. It *does* open the vanilla CC plugins
  (`ccbgssse001-fish.esm` …) by full path as `create miss` (passthrough).
- So the engine builds its plugin set by **enumerating the Data directory**, and
  it only opens plugins it found there. Mod plugins live only in the virtual
  Data, so if enumeration is vanilla they're invisible → dropped → on exit the
  game rewrites an empty plugins.txt.
- The tell: **306 directories were tracked but `[NtQueryDirFile]` fired 0 times**
  across a 152k-line in-world session. Impossible unless enumeration uses a
  syscall we don't hook.

Root cause: we hooked only **`NtQueryDirectoryFile`**. Windows 10 1709+ routes
`FindFirstFileEx`/`FindNextFile` through **`NtQueryDirectoryFileEx`** (RestartScan
/ ReturnSingleEntry folded into a `QueryFlags` bitmask). The legacy variant is
effectively dead on modern Windows, so our entire directory-merge was bypassed.
Loose mesh/texture mods (SMIM) still worked because the engine probes those by
*name* (`qfull`/`create` on each `.nif`/`.dds`), which our file/attr hooks catch;
only *enumeration*-dependent discovery (plugins) was broken. Mod BSAs still opened
because they're opened by explicit name from the active list.

Fix: hook `NtQueryDirectoryFileEx` too (`vfs/hook/hook_dir.cpp`,
`Hook_NtQueryDirectoryFileEx`; shared merge body factored into
`TryMergedDirQuery`; typedef/decl in `hooks.h`; resolve+attach/detach in
`dllmain.cpp`). That got the merge *running* (0 → 1762 `[NtQueryDirFile]` calls)
but plugins *still* didn't load, because of the final gap below.

### The actual blocker: RootDirectory-relative opens (2026-06-14, RESOLVED)

Even with the Ex hook, the Data root was never tracked and mod esps were never
touched. Targeted diagnostics (temporary `[diag]` logging in the open hooks,
since removed) showed the engine accesses Data via **`RootDirectory`-relative
opens**: a handle to the game-root dir plus an ObjectName like `DATA\Skyrim.esm`,
`DATA\ccbgssse001-fish.esm`, … — for every base/CC plugin it loaded. Our hooks
bailed on the first line whenever `ObjectAttributes->RootDirectory` was set
(`if (oa->RootDirectory) return false`), so:
- The engine's **relative existence check** (`NtQueryFullAttributesFile` on
  `DATA\<plugin>`) for a mod plugin fell through to vanilla Data → "not found" →
  the plugin was dropped and its esp was never even opened (hence *zero* mod-esp
  references in the log, full or relative). Base/CC passed because they're real
  files in vanilla Data.
- Mod BSAs still loaded because the archive loader opens `<name>.bsa` by **full**
  path, a code path that doesn't gate on esp existence.

Fix (`vfs/hook/hook_file.cpp`): new `ResolveDataPath` / `ResolveRelativeToHandle`
resolve a relative open's parent handle to a full path (via
`GetFinalPathNameByHandleW`, pre-filtered to `data`/`data\…` names so the syscall
stays off the hot path) and run it through the normal Data logic. Applied in all
three places that previously rejected `RootDirectory`: `TryRedirect` (file opens),
the dir-tracking branches (so relative `Data` dir opens get tracked + merged), and
`TryRedirectAttr` in `hook_query.cpp` (existence checks). `ResolveDataPath` is
declared in `hooks.h` so the query hook shares it. **Verified in-game:** LAL lands
in the Mara cell, RW2 water at Riverwood; the three regression mods still work.

Lesson: ntdll file hooks must handle `RootDirectory`-relative `OBJECT_ATTRIBUTES`,
not just absolute paths — the engine relies on them heavily.

**BSAs needed no work.** All test mods' BSAs match an active plugin name
(`Foo.bsa` / `Foo - Textures.bsa` ↔ `Foo.esp`), which SSE/AE auto-loads once the
plugin is active. No odd-named BSA → no `sResourceArchiveList` registration was
required. RW2/SMIM are loose-only. Keep the archive-list path (below) for a future
mod that ships a mismatched-name BSA.

## Mod-loading techniques still unhandled

Roughly in likelihood-of-biting order. (Write redirection for modding tools —
DynDOLOD/Nemesis/BodySlide — is a known gap and intentionally **out of scope for
now**.)

1. **Mod-provided BSAs.** A mod's own `.bsa` only auto-loads if it's in
   `sResourceArchiveList`/`List2` *or* its name matches an active plugin
   (`MyMod.bsa` ↔ `MyMod.esp`). SkyUI worked by naming luck; the current test
   mods all match a plugin name so this hasn't bitten yet. Odd-named BSAs still
   need explicit archive-list registration (or a dummy plugin).
2. **Plugin (.esp/.esm/.esl) discovery.** The game/launcher enumerates `Data` to
   list available plugins, not just read by name. The new directory-merge should
   expose them — verify a mod's `.esp` actually loads, not just its meshes.
3. **SKSE plugin DLLs** (`Data\SKSE\Plugins\*.dll`). SKSE enumerates that folder;
   a huge category of mods ships DLLs. Confirm the merge exposes mod-provided
   ones (this dir is already enumerated through our hook at startup).
4. **Loose Papyrus scripts** (`Data\scripts\*.pex`). Same merge dependency;
   `scripts\` is already enumerated, so likely fine — confirm with a script mod.

## Where the code lives

- `vfs/hook/shared_map.{h,cpp}` — `ResolveDir`, `IsModdedTopDir`, `m_moddedTopDirs`.
- `vfs/hook/hook_file.cpp` — dir-open redirect + tiered miss logging.
- `vfs/hook/hook_query.cpp` — existence-check dir redirect + tiered miss logging.
- `vfs/hook/dllmain.cpp`, `log.h` — `g_vfsLogFull` read from `VFS_LOG_FULL`.
- `internal/vfs/process.go` — `LaunchWithDll(exe, logFull)` sets the env var.
- `internal/vfs/hooklog.go` — parses `[probe]` lines.
- `app.go`, `internal/store/store.go` — `LogFull` config plumbing.
- `frontend/src/components/ActivityFeed.tsx` — feed + toggle.
- `internal/plugins/tes4.go` — TES4 header parse (`IsMaster`, `Masters`).
- `app.go` — `loadOrderLocked`, `stabilizeByMasters`, `availablePluginPathsLocked`,
  `writePluginsTxt` (writes the order with `*`, skipping official base masters).
