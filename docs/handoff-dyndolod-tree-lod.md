# Handoff — DynDOLOD tree LOD "pop-in" (trees render only when very close)

**Problem:** Trees pop in when the player gets within roughly 100 feet of them.
Many trees have no distant LOD — they only render when you get close and pop in. Happens to
**NOTWL trees and other trees**. **Buildings / object LOD work fine. Not grass.** Persisted across
**both** a billboard tree-LOD run and an Ultra (3D) tree-LOD run.

**Goal of this handoff:** decide whether this is a config/tuning issue (and which lever) or something
else, without re-deriving the ~2 days of diagnosis already done. Everything in the *loader's* domain is
confirmed working; the remaining issue is DynDOLOD LOD behavior.

---

## Environment

- **Loader:** custom Skyrim Mod Loader (two-process VFS: Go/Wails app + C++ Detours hook). Mods run
  through a virtual `Data\` merge; tools launched via `vfs-provider.exe --dll vfs-hook.dll`.
- **Active pack:** `Gameplay` — instance root `<instance>`.
  - Mods: `<instance>\mods`
  - Profile: `<instance>\profiles\Gameplay` (`modlist.txt`, `plugins.txt`, `Skyrim.ini`, `SkyrimPrefs.ini`)
  - App-private: `<instance>\.sml` (overwrite, gen output, tools, config.json w/ DPAPI Nexus key)
  - Generated LOD (active overlay): `<instance>\.sml\gen\Gameplay\DynDOLOD` (3 plugins, 2634 files)
- **Game:** SSE 1.6.1170, SKSE 2.2.6. Documents redirected to **OneDrive**
  (`%OneDrive%\Documents\My Games\Skyrim Special Edition\`).
- **DynDOLOD stack (all enabled):**
  - DynDOLOD 3.00 Alpha-205 (standalone `TexGenx64.exe` / `DynDOLODx64.exe` in `.sml\tools\dyndolod`)
  - DynDOLOD Resources SE 3.00 Alpha-59
  - DynDOLOD DLL NG + Scripts 3.00 Alpha-41 (`SKSE\Plugins\DynDOLOD.DLL`)
  - PapyrusUtil AE SE 4.6
- **Run order used:** PGPatcher → TexGen → DynDOLOD, all inside the VFS.

### Tree / grass mods active (the relevant conflict surface)
```
+Ulvenwald 3.3.2
+Skyking Fantasia Landscapes 2k
+Nature of the Wild Lands (NOTWL)          <- dominant 3D tree overhaul; trees are STAT + large refs
+Slightly Bigger Trees - NOTWL            <- scales NOTWL trees UP
+Nature of the Wildlands - COTN Falkreath
+Nature of the Wildlands - COTN Morthal
+Veydosebrom Regions (grass)
+NoGrassias Ultimate (grass)
+Landscape Fixes For Grass Mods
```

---

## CONFIRMED WORKING — do NOT re-diagnose these

1. **VFS runs DynDOLOD/TexGen/LODGen correctly.** Fixed a real loader bug to get here: the hook only
   propagated into `SkyrimSE.exe` children, so `LODGenx64Win10.exe` (spawned by DynDOLOD) ran outside the
   VFS and saw no mods (Code 404, "file not found meshes\lod\..."). Fix: install CreateProcess hooks in the
   **Tool** role and propagate into any **x64** child (bitness-gated). See `vfs/hook/dllmain.cpp`
   (`ShouldPropagateW/A`, `IsX64Image`) — built + deployed to `build/bin`, repo root, and
   `vfs/build/Release/Release`. Memory: `tool-child-process-propagation`.
2. **DynDOLOD DLL NG loads + initializes at game runtime inside the VFS.** Runtime log
   (`OneDrive\...\SKSE\DynDOLOD.log`) shows: `Trampoline initialized`, `DynDOLOD Patch installed`,
   save/load + Papyrus handlers installed, and it **reads the current data**:
   `Reading file Data/SKSE/Plugins/DynDOLOD_Data/DynDOLOD_NG_Worlds.txt` and `..._Tamriel.txt`.
3. **DynDOLOD_Data is current, not stale.** Files in
   `gen\Gameplay\DynDOLOD\SKSE\plugins\DynDOLOD_Data\` timestamped 07-04 14:23–14:25, matching the run's
   plugins (14:29). `DynDOLOD_NG_Tamriel.txt` = 380KB.
4. **Object LOD + occlusion generated and render.** 2490 `.bto` across all worlds w/ seasonal AUT/WIN
   variants (Seasons of Skyrim active). Buildings/rocks LOD confirmed working in-game by user.
5. **Plugins active + correctly ordered.** `plugins.txt` / game `Plugins.txt` contain `*DynDOLOD.esm`,
   `*Occlusion.esp`, `*DynDOLOD.esp`. Loader auto-surfaces gen-overlay plugins (see
   `app.go:availablePluginPathsLocked` scanning `GenDir` subfolders).
6. **Tree billboards + models exist and are served.** TexGen generated 615 tree billboards for NOTWL alone
   (plus Ulvenwald, vanilla, DLC, several others) into
   `gen\Gameplay\TexGen\textures\terrain\lodgen\`. **NOTWL ships 122 of its own pre-made tree LOD models**
   (`<mod>\meshes\dyndolod\lod\trees\*passthru_lod.nif`); the VFS serves them correctly
   (`[probe] create hit meshes\dyndolod\lod\trees\...passthru_lod.nif -> NOTWL mod\...`).
7. **Masters/CC cleaned.** All 5 needed masters + 74 Creation Club files QuickAutoClean'd into
   `.sml\overwrite\Gameplay` (deleted-reference gates cleared). CWE swapped to Normal 1.5 (fixed an
   unresolved FormID).

## RULED OUT (with evidence)

- **VFS write-gap:** instrumented 25MB full VFS trace of a fresh DynDOLOD run → **0 write-capture failures,
  0 dir-create failures, 0 create-misses** on any `meshes\dyndolod\lod\trees` path. The tree LOD models
  aren't "failing to write" — they're read-served from mods. `hook_file.cpp` already implements
  write-capture + virtual-dir-create into the overwrite layer.
- **Generation failure / missing output:** the "0 passthru_lod.nif in output" was a false lead — those are
  intermediate; NOTWL provides the runtime models. Object_Report shows NOTWL trees get proper
  `Level0/1/2` LOD assignments.
- **DLL not loading / stale data / plugins inactive / grass confusion:** all disproven above.

---

## Key measurements

| Metric | Billboard run | Ultra run (current) |
|---|---|---|
| Tree LOD form | `.btt` tiles (5233) | 3D baked into object LOD (`0 .btt`, 18 `.lst`) |
| Object LOD `.bto` total | 2298 MB | 2361 MB (+63 MB = 3D tree geometry) |
| User result | "lots of trees, but also not" | NOTWL + other trees pop in |

- NOTWL trees are **STAT records that are large references** (28+ flagged `AddLargeRefBug` in the debug log),
  replacing vanilla large-reference trees (e.g. STAT `0200CE11` replaces `DLC1TreeWinterAspenSnow03`).
- DynDOLOD run used **High preset + Ultra + Large** (3D tree LOD, incl. large-ref trees). "Downgrade FarGrid
  → NearGrid" and "Upgrade NearGrid → FarGrid" were checked; "Large reference bugs workarounds" ON.

### Current LOD-relevant INI (`profiles\Gameplay\SkyrimPrefs.ini`)
```
uLargeRefLODGridSize      = 11
fBlockLevel0Distance      = 60000
fBlockLevel1Distance      = 90000
fBlockMaximumDistance     = 250000
fTreeLoadDistance         = 75000
fLODFadeOutMultObjects    = 30
fLODFadeOutMultItems      = 10
fLODFadeOutMultActors     = 15
bDrawLandShadows          = 1
```
(`Skyrim.ini` had no `[TerrainManager] fTreeLoadDistance` / grid overrides — values above are the effective ones.)

---

## Leading hypotheses (ranked) & experiments to try

The symptom "buildings LOD fine, many trees only render up close, DLL+data+object-LOD all correct" most
strongly implicates **large-reference tree handling** and/or **multiple-tree-mod conflicts**, not the loader.

### H1 — Multiple conflicting tree overhauls; the winning tree per cell has no matching LOD
NOTWL + Ulvenwald + Slightly Bigger Trees + 2 COTN NOTWL patches + Skyking Fantasia all touch trees/landscape.
Whichever mod wins a given cell decides the placed tree; DynDOLOD only makes LOD for what it resolves. If a
winning tree's base/model wasn't billboarded/covered, that tree has no LOD → pop-in, scattered across areas.
- **Test:** in-game, walk to a popping tree, open console, click it → note the FormID/plugin. Run xEdit and
  check whether that base record has a DynDOLOD LOD assignment / billboard. Repeat for a few. If the poppers
  are consistently from one mod (or one that loses/wins unexpectedly), it's a load-order/coverage issue.
- **Also:** verify load-order winner for trees matches what got billboards. `Slightly Bigger Trees` scaling
  NOTWL trees up can worsen the visual "no LOD" gap.

### H2 — Large-reference tree LOD handoff (uLargeRefLODGridSize)
Large-ref trees render the **full model** within `uLargeRefLODGridSize` (=11) cells, then must hand to object
LOD. "Appears when I get close" = you're entering the large-ref grid; beyond it the far LOD may be missing or
mismatched.
- **Test A (fast, no regen):** temporarily lower/raise `uLargeRefLODGridSize` won't add LOD but changes where
  the full model loads — use only to confirm the boundary is the large-ref grid.
- **Test B:** confirm the large-ref far LOD actually exists: are the popping trees large refs? (console:
  large refs show a specific ref type / `getavinfo` won't help — use xEdit to check the REFR's "Large ref"
  worldspace list, or DynDOLOD's `..._Object_Report.txt`).
- **Fix path if confirmed:** regenerate with attention to the large-reference options, or verify
  `DynDOLOD_NG_Tamriel.txt` contains dynamic-LOD entries for those refs.

### H3 — Save-game / dynamic-LOD initialization
DynDOLOD 3 dynamic LOD initializes on the save via the DLL/scripts. Testing on a save made before this output
(or a dirty save) can leave dynamic tree LOD uninitialized.
- **Test:** from **main menu → console `coc whiterun`** (fresh) or a brand-new game, go outdoors and look at
  distant trees. If LOD is correct on a fresh game but not on the old save, it's save state — resave/clean or
  use DynDOLOD's re-init.

### H4 — Tree-LOD distance/fade tuning
If LOD *exists* but fades too near, it's `fLODFadeOutMultObjects` / block distances / `fTreeLoadDistance`.
Less likely since **object LOD (same distances) looks fine**, but tree LOD has its own atlas/level behavior.
- **Test:** in a popping spot, `tll` (toggle LOD) console — if distant trees appear/disappear with `tll`, LOD
  geometry exists and it's a distance/fade or level issue; if nothing appears, the LOD geometry is absent for
  those trees (→ H1/H2).

### H5 — NOTWL-specific DynDOLOD procedure
NOTWL ships a `DynDOLOD\Render\` asset set and has mod-page DynDOLOD guidance. Confirm its recommended
DynDOLOD rules/settings were applied; NOTWL + DynDOLOD has dedicated support threads.

### Quick triage decision tree
1. `tll` toggles distant trees on/off in a popping area? → geometry exists → **H4** (distance/fade) or level.
2. `tll` shows nothing? → geometry missing → identify a popper's base record (**H1**), check if large ref (**H2**).
3. Fresh `coc` game looks correct but old save doesn't? → **H3** (save state).

---

## Useful paths & commands (for a future session)

- Runtime DLL log: `%OneDrive%\Documents\My Games\Skyrim Special Edition\SKSE\DynDOLOD.log`
- DynDOLOD generation logs: `<instance>\.sml\tools\dyndolod\Logs\`
  (`DynDOLOD_SSE_Object_Report.txt`, `..._ModelsUsed_<World>.txt`, `..._Debug_log.txt` ~291MB, LODGen logs)
- xEdit (headless QAC): `<instance>\.sml\tools\xedit\xTESEdit64.exe -sse -quickautoclean -autoload -autoexit -D:<datapath> <plugin>`
- VFS tool hook log (per launch, overwritten): `%TEMP%\vfs-hook-tool.log`
  (relevant events always logged: `[overwrite] capture`, `[overwrite] dir-create`, `[probe] create hit/miss`)
- **VFS conflict priority:** BOTTOM of `modlist.txt` / lower in Mods list WINS
  (`app.go` deployMap `Priority: n-1-i`). Gen overlays (`gen\<pack>\<Tool>`) fold in as TOP-priority.
- Re-running DynDOLOD: it must NOT see its own previous output. Stash
  `gen\Gameplay\DynDOLOD` aside (outside `gen\` so it isn't overlaid), `Refresh` to drop the plugins, run,
  then move `DynDOLOD_Output` back into `gen\Gameplay\DynDOLOD`.

## Current on-disk state (as of handoff)

- **Active:** `gen\Gameplay\DynDOLOD` = the Ultra run (3 plugins, 2634 files) — restored and live.
- **Backups (restorable, on E:):**
  - `.sml\_dyndolod_billboard_backup` (~2.6GB, the billboard run)
  - `_dyndolod_ultra_run1` was consumed back into `gen` (empty/removed)
  - A redundant **run2** may still be running / have left output in `.sml\tools\dyndolod\DynDOLOD_Output`
    (identical to the active output — safe to discard; abort `DynDOLODx64.exe` if still running).
- Pre-created (harmless) write-capture dir: `.sml\overwrite\Gameplay\meshes\dyndolod\lod\trees` (empty).

## Security / housekeeping (do not skip)

- ⚠️ **Nexus API key was exposed in an old transcript — regenerate it at nexusmods.com.** It lives
  DPAPI-encrypted in `.sml\config.json`; never print/commit it.
- Optional loader fix still queued: installer `..`-path-guard drops valid filenames containing `..`
  (`internal/toolinstall` routeEntry) — dropped 2 Markarth Resources meshes this session; worth patching.
