# Skyrim Mod Loader

A Mod Organizer 2-style mod manager for Skyrim Special Edition with a **runtime
virtual file system**: mods live in their own folders and are projected into the
game's `Data` directory at runtime by hooking NT file APIs inside the game
process. **No game files are ever copied, moved, or overwritten.**

## How it works

```
┌─────────────────────┐   shared memory    ┌──────────────────────────┐
│  skyrim-mod-loader  │ ─────────────────▶ │  SkyrimSE.exe            │
│  (Wails: Go+React)  │  virtual→real map  │   └─ vfs-hook.dll        │
│                     │                    │      (Detours hooks on   │
│  vfs-provider.exe ──┼── DLL injection ──▶│       NtCreateFile etc.) │
└─────────────────────┘                    └──────────────────────────┘
```

- The app scans your mods directory, resolves conflicts by priority
  (first-writer-wins, like MO2's left-pane order), and serializes the
  `virtual path → real path` map into a named shared-memory section.
- The hook DLL gets into the game one of two ways (see **Injection modes** below):
  SKSE plugin (preferred) or `vfs-provider.exe` CreateRemoteThread injection.
- The DLL hooks `NtCreateFile`, `NtOpenFile`, `NtQueryAttributesFile`,
  `NtQueryFullAttributesFile`, `NtQueryDirectoryFile`, `NtClose` and redirects
  any access under `<game>\Data` to the winning mod file. Directory listings
  are merged so the game "sees" mod files that aren't really there.
- The DLL writes `%TEMP%\vfs-hook.log`; the app tails it live (the **Activity**
  panel) so you can watch every redirect happen.

## Injection modes

The app picks a mode automatically based on whether an **SKSE loader** is set in
Settings:

### SKSE plugin mode (preferred)

**You don't have to visit the SKSE website.** Open Settings ⚙, set your Game
Path, and Save — if SKSE isn't installed, a **Download & Install SKSE** button
appears. It detects your exact Skyrim version, downloads the matching SKSE build
straight from skse.silverlock.org, extracts it into the game folder, and sets
the loader path for you. (If you already have SKSE, the app auto-detects
`skse64_loader.exe` next to `SkyrimSE.exe` — nothing to do.)

`vfs-hook.dll` exports the SKSE plugin version block, so it's a valid SKSE
plugin. On Deploy/Launch the app copies it to
`<game>\Data\SKSE\Plugins\vfs-hook.dll`. SKSE `LoadLibrary`'s it during **early
game init** — its `DllMain` installs the NT hooks before the game loads any
assets. Launch just starts the SKSE loader; there's **no CreateRemoteThread, no
external injector, and no timing race**. This is the clean, reliable path and is
how you should run a real test.

> The hook DLL is the one and only real file written into the game folder (an
> additive SKSE plugin, removed on **Stop VFS**). Your actual mods are never
> copied — they stay virtual. This is the same bootstrap tradeoff MO2's usvfs
> makes: the VFS engine itself can't be virtualized by the VFS it hasn't started
> yet.

### Inject mode (fallback — no SKSE configured)

If no SKSE loader is set, the app launches `SkyrimSE.exe` directly, waits for the
process, and injects `vfs-hook.dll` with `vfs-provider.exe`
(`CreateRemoteThread(LoadLibraryW)`). Works, but the injection is the part most
likely to be flagged by AV/EDR, and the hook lands a moment after the process
starts rather than before asset loading. Prefer SKSE mode when you can.

The current mode is shown as an **SKSE / Inject** badge in the bottom bar.

## State on disk

| What | Where |
|---|---|
| Config (paths, active profile) | `%APPDATA%\SkyrimModLoader\config.json` |
| Profiles (mod order/enabled, plugin order) | `%APPDATA%\SkyrimModLoader\profiles\<id>.json` |
| Hook proof-of-life log | `%TEMP%\vfs-hook.log` |
| plugins.txt (written on deploy; original backed up once to `Plugins.txt.pre-vfs.bak`) | `%LOCALAPPDATA%\Skyrim Special Edition\Plugins.txt` |

## Build

Prereqs: Go 1.23+, Node 18+, Wails v2 CLI (`go install github.com/wailsapp/wails/v2/cmd/wails@latest`),
Visual Studio 2022 (C++ workload, bundled CMake).

```powershell
# 1. C++ VFS (hook DLL + injector)
make vfs        # or run the two cmake commands from the Makefile manually

# 2. App (also copies the VFS binaries next to the exe)
make app

# Result: build\bin\skyrim-mod-loader.exe (+ vfs-hook.dll + vfs-provider.exe)
```

For development, `wails dev` from the repo root works too — the app finds the
VFS binaries in `vfs\build\Release\Release\` automatically.

## End-to-end test with a real mod

1. **Install a test mod.** Easiest: download the mod from Nexus ("manual
   download") and **drag the `.zip`/`.7z` straight onto the app window** —
   no extracting:
   - **Simple mods** (SkyUI, most texture/mesh mods) are unpacked into your mods
     folder automatically.
   - **FOMOD installers** (mods with option pickers) open a wizard — choose your
     options, click Install, and only the selected files are extracted. Same flow
     as MO2/Vortex.

   The mods folder is `%USERPROFILE%\SkyrimMods` by default (changeable in
   Settings ⚙). You can also install by hand: each mod is **one subfolder whose
   contents mirror the Data layout**, exactly like an extracted MO2 mod, e.g.:

   ```
   C:\Users\you\SkyrimMods\
   ├── SkyUI\
   │   ├── SkyUI_SE.esp
   │   └── SkyUI_SE.bsa
   └── SomeTextureMod\
       └── textures\
           └── landscape\...
   ```

   (Dropping a mod *folder* onto the window works too. `.rar` isn't supported —
   re-save as `.zip`/`.7z` or extract it to a folder and drop that.)

2. **Run `build\bin\skyrim-mod-loader.exe`.** Open Settings ⚙ and verify:
   - *Game Path* — auto-detected from your Steam libraries on first launch. If
     it's blank or wrong, click **Auto-detect** (or type the folder containing
     `SkyrimSE.exe`),
   - *Mods Directory* points at the folder above,
   - *SKSE* — after saving the game path, use the **Download & Install SKSE**
     button (or it auto-detects an existing install). This enables the reliable
     SKSE-plugin path (recommended; required for SkyUI anyway). Skip it to use
     the CreateRemoteThread fallback.
   Save, then click **Scan** in the Mods panel. The bottom-bar badge shows
   **SKSE** or **Inject** accordingly.

3. **Enable the mod** (checkbox) and drag to set priority — index 1 is the
   highest priority and wins conflicts. Click a mod to see exactly which files
   it overrides / is overridden by. Everything you do here persists and
   survives a restart.

4. **Click "Launch Skyrim".** This deploys the VFS map to shared memory and
   writes `plugins.txt` (so `.esp` mods are activated). Then:
   - **SKSE mode:** stages `vfs-hook.dll` into `Data\SKSE\Plugins\` and starts
     the SKSE loader; SKSE loads the hook itself during startup.
   - **Inject mode:** starts `SkyrimSE.exe`, waits for it, and injects the DLL.

   The status bar turns **Active** with the game PID once the hook attaches.

   (You can also press **Deploy VFS** first and start the game yourself. In SKSE
   mode that stages the plugin for your next manual launch; in either mode, if
   `SkyrimSE.exe` is already running, Deploy injects into it.)

5. **Watch the proof.** Click **Activity** in the bottom bar: you'll see
   "Hook attached (PID …)", "Map loaded", "Hooks installed", and a live feed of
   `[NtCreateFile] redirect: textures\... -> C:\Users\you\SkyrimMods\...`
   lines with a running counter as the game loads modded files. In-game, the
   mod's effect is visible (SkyUI menus / your textures) even though the real
   `Data` folder was never touched.

## Important notes & caveats

- **Same elevation level required (Inject mode).** The injector opens the game
  process, so run the app the same way you run the game (both normal user, or
  both admin). If injection fails with `OpenProcess failed: 5`, elevation
  differs. SKSE mode doesn't inject, so this doesn't apply there.
- **Timing.** In SKSE mode the hook loads during early game init, before asset
  loading — no race. In Inject mode it lands ~2 s after `SkyrimSE.exe` appears;
  loose-file content is read continuously afterwards, so it still applies.
  `plugins.txt` is written at deploy time in both modes, so `.esp`/`.bsa` mods
  are picked up by the game's own loader.
- **Stop VFS** unpublishes the map and removes the staged SKSE plugin for future
  launches. It cannot un-hook a running game (hooks stay until the game exits —
  they pass everything through once the map is gone).
- Inject mode uses classic `CreateRemoteThread` DLL injection (same family of
  technique as MO2's usvfs) and may be flagged by anti-cheat-style tooling. SKSE
  mode avoids that entirely. Use on your own single-player install.
- The FOMOD installer covers the common cases (option groups, condition flags,
  required/conditional files). It does not yet evaluate dynamic *step visibility*
  or file/version dependencies, and doesn't render option preview images — it
  shows names + descriptions. `.rar` archives aren't supported.

## License

Copyright (C) 2026 Blake Puls

This project is free software under the [GNU General Public License v3.0](LICENSE).
It comes with no warranty.

It includes a prebuilt copy of [libloot](https://github.com/loot/libloot) by
Oliver Hamlet, licensed under the GPL, version 3 or later. The version bundled
here and its download link are in `scripts/fetch-libloot.ps1`.
[Detours](https://github.com/microsoft/Detours) by Microsoft (MIT) is downloaded
when the C++ part is built.
