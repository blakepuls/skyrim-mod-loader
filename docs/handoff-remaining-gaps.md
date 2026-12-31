# Handoff: remaining mod-loading gaps

The VFS now loads loose files, BSA mods, **plugins with correct master/
dependency order**, **loose Papyrus scripts**, and **DLL-based SKSE plugins**
(verified in-game: SMIM, SkyUI, USSEP, Alternate Start, RW2, Point The Way,
ConsoleUtilSSE + Address Library all work). This doc covers what's left.

## Read first

- `docs/handoff-loose-file-dirs.md` — the full story of how plugin loading was
  fixed, ending in the **RootDirectory-relative open** fix (the key technique).
- Memory notes: `relative-handle-opens.md`, `plugin-master-load-order.md`,
  `loose-file-dir-existence.md`, `hook-injection-hang-fix.md`.
- Key source: `vfs/hook/hook_file.cpp` (`ResolveDataPath`, `TryRedirect`,
  `OpenIsDirectory`, the dir-tracking branches), `vfs/hook/hook_query.cpp`,
  `vfs/hook/hook_dir.cpp` (`TryMergedDirQuery`, both `NtQueryDirectoryFile` +
  `…Ex`), `vfs/hook/dir_enumerator.cpp`, `vfs/hook/shared_map.{h,cpp}`.
  Go: `app.go` (`deployMap`, `writePluginsTxt`, `loadOrderLocked`,
  `availablePluginPathsLocked`, `ensureArchiveInvalidation`),
  `internal/vfs/mapping.go` (`BuildMap`), `internal/plugins/tes4.go`,
  `internal/scanner/scanner.go`.

## Build / deploy / test workflow

- Build hook + provider: `make vfs` (CMake + MSVC). Copy binaries into the app:
  `cp vfs/build/Release/Release/vfs-hook.dll build/bin/` and the same for
  `vfs-provider.exe` (or `make app`, which also rebuilds the Wails app).
- **The game must be fully closed to overwrite `build/bin/vfs-hook.dll`** (it's
  loaded into SkyrimSE.exe; a lingering process keeps it locked — check
  `Get-Process SkyrimSE`).
- Telemetry: flip **"Full depth"** in the Activity feed (sets `VFS_LOG_FULL`),
  launch, then grep `%TEMP%\vfs-hook.log`. The log truncates per launch.
  - `[probe] … hit  X -> …mod store path` = redirected into a mod.
  - `[probe] … miss X` = fell through to vanilla Data (passthrough; not an error
    for vanilla files).
  - `[NtQueryDirFile] … rel='…'` = a merged directory enumeration.
  - Useful: `grep -iE "(hit|miss).*<modfile>" "$TEMP/vfs-hook.log"`.
- Always finish with an in-game smoke test, not just the log.

---

## Gap 1 — SKSE plugin DLLs (`Data\SKSE\Plugins\*.dll`, `*.bin`)  [✅ VERIFIED 2026-06-14]

**Verified in-game:** ConsoleUtilSSE NG + Address Library (All-in-one) load from
the mod store on AE 1.6.1170. `skse64.log` shows `plugin ConsoleUtilSSE.dll …
loaded correctly`; the VFS log shows `create hit skse\plugins\consoleutilsse.dll`
and `versionlib-1-6-1170-0.bin` opening from the mod store.

**Two bugs had to be fixed to get here:**

1. **NT directory-filter wildcards** (`vfs/hook/dir_enumerator.cpp`,
   `MatchesFilter`). SKSE discovers plugins via `FindFirstFile("*.dll")`, which
   Win32 translates into the **NT-namespace expression `<.dll`** — `<` is the
   DOS_STAR wildcard (also `>` = DOS_QM, `"` = DOS_DOT). The old matcher used
   `PathMatchSpecW`, which only knows `*`/`?` and treats `<` as a literal, so it
   rejected **every** name and SKSE saw zero plugins (`NtQueryDirFile -> status=
   0xC0000023 info=0`). Fixed by matching with `RtlIsNameInExpression` (ntdll) —
   the same routine the kernel uses — plus caching the `FileName` filter across
   calls (the kernel only takes it on the first call / RestartScan), in
   `hook_dir.cpp`. Loose `.pex`/textures dodged this because those enums use the
   filter `*` or none. **This bug broke every SKSE plugin and any filtered dir
   scan; it was invisible until something enumerated with a `*.ext` filter.**

2. **Installer stripped real Data folders** (`internal/modinstall/archive.go`,
   `rootPrefix` + `dataRootDirs`). An SKSE-plugin archive whose only top folder
   is `SKSE\` (Address Library, ConsoleUtilSSE) had `SKSE\` stripped as a "vanity
   wrapper", landing the DLL at `Plugins\…` where the game never looks. Now a
   single top folder that is a recognized Data dir (`SKSE`, `meshes`, `textures`,
   …) is kept; only genuine wrappers (e.g. `SkyUI/`) are stripped.

Also note: a defensive stale-enum-cache guard was added (`DirEnumState.dirRelPath`
+ path check in `GetOrBuildEnumState`) for genuine within-session handle-value
reuse. It was *not* the cause of the Gap 1 failure (a fresh process starts with an
empty `g_enumStates`) but is kept as cheap insurance.

## Gap 2 — Loose Papyrus scripts (`Data\Scripts\*.pex`)  [✅ VERIFIED 2026-06-14]

**Verified:** the `zzz-vfs-pex-test` mod (byte-identical copies of vanilla
`form/quest/objectreference/actor/activemagiceffect.pex`) shows `create hit
scripts\quest.pex -> …\zzz-vfs-pex-test\Scripts\…` etc. in the VFS log — loose
`.pex` open from the mod store. (No Papyrus compiler / Creation Kit on this
machine, so a custom-behavior visible test wasn't possible; the log is the proof.)

## Gap 3 — Odd-named BSAs (no matching active plugin)  [implemented; needs in-game verify]

**Status (2026-06-14):** Implemented. `scanner.ScannedMod.Archives()` lists a
mod's root-level `*.bsa`; `app.go` `orphanArchivesLocked()` flags any whose owner
name (BSA base minus a trailing ` - Textures`/` - Voices` suffix and `.bsa`)
matches no active plugin from `loadOrderLocked()`. `ensureArchiveInvalidation`
now takes the orphan list and, via new `getIniSectionValue` + `mergeArchiveList`
helpers, appends them to `[Archive] sResourceArchiveList2` in `Skyrim.ini`,
preserving existing entries and de-duping case-insensitively. The one-time
`.pre-vfs.bak` backup and `skyrimIniCandidates()` (OneDrive-aware) paths are
reused. Unit tests: `TestArchives`, `TestGetIniSectionValue`,
`TestMergeArchiveList`. **Still TODO:** the in-game verify below.



**Why:** Skyrim auto-loads `<PluginName>.bsa` and `<PluginName> - Textures.bsa`
only when `<PluginName>` is an active plugin. A mod that ships a BSA whose base
name doesn't match an active plugin (e.g. `Foo - Main.bsa` alongside `Foo.esp`,
or a texture-only mod with a standalone BSA and no plugin) will silently drop
those assets. All current test mods match by name, so this hasn't bitten yet.

**What to do:** Register orphan BSAs in `Skyrim.ini`'s
`[Archive] sResourceArchiveList2` (this is how MO2 handles it; the simplest path
for our VFS).
- In Go, during `deployMap`/`ensureArchiveInvalidation`: for each enabled mod,
  enumerate root-level `*.bsa`. For each BSA, compute the "owner" name by
  stripping a trailing ` - Textures`/` - Voices` suffix and the extension. If no
  active plugin (from `loadOrderLocked`) matches that owner name (case-insens.),
  the BSA is an orphan.
- Append all orphan BSA filenames (comma-separated) to `sResourceArchiveList2`
  in `Skyrim.ini`, preserving any existing value. Keep the one-time `.pre-vfs.bak`
  backup convention already used by `ensureArchiveInvalidation`.
- **Skyrim.ini gotcha:** this machine's effective ini is under the OneDrive-
  redirected Documents (`%OneDrive%\Documents\My Games\Skyrim
  Special Edition\Skyrim.ini`), not plain Documents — reuse the existing
  `skyrimIniCandidates()` logic; don't hardcode the plain path.

**Where:** `app.go` `ensureArchiveInvalidation` (extend it) +
`internal/scanner` (a helper to list a mod's root BSAs, analogous to
`Plugins()`).

**Status (2026-06-14): implemented, not yet in-game verified.** `scanner
.Archives()` lists root `*.bsa`; `app.go orphanArchivesLocked()` flags ones whose
owner (base minus ` - Textures`/` - Voices`) matches no active plugin from
`loadOrderLocked()`; `ensureArchiveInvalidation(orphanBSAs)` merges them into
`sResourceArchiveList2` via `getIniSectionValue`/`mergeArchiveList`.
**Known limitation:** `mergeArchiveList` is *additive only* — it never removes an
entry we previously added once a BSA stops being an orphan (e.g. after a test
rename is reverted). Stale entries point at a missing archive (Skyrim logs a
warning, harmless) until manually cleaned or restored from `.pre-vfs.bak`. A
follow-up could reconcile (drop our previously-added entries no longer present).

**Verify:** temporarily rename a working mod's BSA so it no longer matches its
plugin (e.g. `point the way.bsa` → `ptw-extra.bsa`), confirm the assets vanish
in-game, then confirm registering it via `sResourceArchiveList2` brings them back
and the log shows the BSA opening.

## Gap 4 — Write redirection (the big one)  [implement; largest task]

**Why:** Tools that generate output *into* Data — DynDOLOD, Nemesis/FNIS,
BodySlide, xEdit caches — and mods/SKSE plugins that write config/cache files at
runtime currently write into (or fail against) vanilla Data. This is the main
thing between this and a full MO2-style manager. Saves are unaffected (they live
in Documents, not Data).

**Design (MO2-style "overwrite" folder):**
- Add a writable **overwrite directory** (e.g. `<modsDir>\.overwrite` or a
  configured path), treated as the highest-priority, always-last mod layer.
- In `vfs/hook/hook_file.cpp` `Hook_NtCreateFile`, branch on write intent:
  `CreateDisposition` is `FILE_CREATE` / `FILE_OPEN_IF` / `FILE_OVERWRITE_IF` /
  `FILE_SUPERSEDE`, or `DesiredAccess` includes write bits. For a Data-relative
  path with write intent:
  - If the file already maps to a mod file (`LookupFile`): MO2 "redirects writes
    to the source mod" — decide policy (write-back to the owning mod vs. copy-on-
    write into overwrite). Simplest correct default: **copy-on-write into the
    overwrite dir** and redirect there, so source mods stay pristine.
  - If unmapped: redirect the create to `<overwrite>\<relPath>`, creating parent
    dirs first (the tree won't exist yet).
- Handle directory creation (`FILE_DIRECTORY_FILE` + create dispositions) by
  mkdir-ing under overwrite.
- Handle **deletes/renames**: `NtSetInformationFile` with
  `FileDispositionInformation`/`FileRenameInformation` (currently unhooked) — at
  minimum redirect them to the overwrite copy; a full solution needs a whitelist/
  tombstone model. Scope this carefully; a first cut can support create+write
  only and leave delete/rename as a known limitation.
- Surface the overwrite dir in the UI (its contents are "new files a tool made")
  so the user can promote them into a real mod, like MO2.

**Where:** new write-path logic in `hook_file.cpp` (+ a new
`NtSetInformationFile` hook in `dllmain.cpp`/`hooks.h`/`hooks` if doing delete/
rename); overwrite-dir plumbing in `internal/vfs/mapping.go` (`BuildMap` already
takes priority-ordered `ModInput`s — add the overwrite layer last) and `app.go`.
The shared map only carries *reads* today; writes are resolved live in the hook,
so most of this is C++ side.

**Verify:** run BodySlide or DynDOLOD against the virtualized Data (or a simple
test: a tool/script that writes `Data\test\out.txt`), confirm the file lands in
the overwrite dir and **not** in vanilla Data, and that a subsequent read of it
redirects back. Confirm vanilla Data stays untouched (`git status`-style: diff the
real Data dir before/after).

## Gap 5 — ESL / FE-space limits  [minor; skip unless it bites]

We order ESL/ESL-flagged plugins as masters but don't enforce the 254 regular +
4096 light slot limits or FE-space assignment. Irrelevant for a small personal
pack; revisit only if a profile grows past the limits (symptom: the engine drops
plugins past slot 254 even though masters are fine).

## Gap 6 — Performance: cache resolved root-handle paths  [polish]

`ResolveRelativeToHandle` calls `GetFinalPathNameByHandleW` on every
RootDirectory-relative Data open (pre-filtered to `data\…` names). Not observed
to stutter, but if heavy streaming scenes do, cache RootDirectory handle → path
(invalidate in the `NtClose` hook, using the same `g_trackedDirCount`-style
lock-free gate to stay off the hot path during early startup).

---

## Acceptance

- [x] A DLL-based SKSE mod loads (SKSE log + in-game), assets from the mod store.
      *(ConsoleUtilSSE NG + Address Library, 2026-06-14.)*
- [x] A loose-script mod works in-game; `.pex` opens from the mod store.
      *(`zzz-vfs-pex-test`, 2026-06-14.)*
- [ ] An orphan-named BSA loads after `sResourceArchiveList2` registration;
      removing the registration makes it disappear (proves it's doing the work).
- [ ] (Write redirection) A tool/mod writing into Data lands in the overwrite dir;
      vanilla Data is untouched; the written file reads back via redirect.
- [ ] No regression: SMIM/SkyUI/USSEP/LAL/RW2/Point The Way still work; injection
      stays stable (the Detours thread-resume + hot-path lock rules still hold —
      see `hook-injection-hang-fix.md`).
- [ ] Skyrim.ini / plugins.txt changes remain backed up (`.pre-vfs.bak`) and
      reversible; no writes into vanilla Data.

Update `docs/handoff-loose-file-dirs.md` (or add a new handoff) with findings.
