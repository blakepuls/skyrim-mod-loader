# Handoff: early injection so loose-file mods work (the SMIM bug)

## TL;DR of the bug (confirmed by diagnostics)

Loose-file mods (SMIM, textures, meshes — i.e. **most** graphics mods) don't take
effect in-game even though install/map/deploy are all correct. BSA-based mods
(SkyUI) DO work.

**Root cause: our hook loads too late.** Skyrim builds its loose-file index during
early engine init — it opens the `Data` directory and decides which loose files
exist *before* SKSE loads its plugins. Our `vfs-hook.dll` is an SKSE plugin, so it
attaches *after* that scan. By then the game has concluded "no loose overrides"
and reads everything from the vanilla BSAs, never re-checking.

Diagnostic proof (in-world, hooked, map verified to contain 1,431 SMIM files):
- Game opens only `Skyrim - Meshes0.bsa`, `Textures0-8.bsa`, … by full path and
  reads meshes/textures **from inside the BSAs**.
- **Zero** loose `data\meshes\…\*.nif` opens, **zero** loose existence checks,
  **zero** `meshes\`/`textures\` directory enumerations through our hook.
- Only `scripts\` / `scripts\source\` were enumerated (SKSE/Papyrus, late).

Why SkyUI works: its `.bsa` is opened *late* (after our hook is up) → redirect
catches it. Loose files are discovered *early* (before our hook) → missed.

**This is why MO2/Vortex inject usvfs *before the game's first instruction*, via
the launcher — not as an SKSE plugin.** We must do the same.

## Goal

Get `vfs-hook.dll` active inside `SkyrimSE.exe` **before its entry point runs**,
while still letting SKSE load (SkyUI etc. need it). Acceptance: with SMIM enabled
and deployed, walking in-world produces `[NtCreateFile] redirect: meshes\…` /
`textures\…` lines in `%TEMP%\vfs-hook.log`, and the meshes visibly change
in-game.

## Approach (Detours-based; we already depend on Detours)

MO2-style "born hooked" via process-creation injection:

1. **Launch through Detours.** New provider mode, e.g.
   `vfs-provider.exe --launch "<skse64_loader.exe>" --dll "<vfs-hook.dll>"`,
   using **`DetourCreateProcessWithDllEx`** (Detours' `detours.h`). This starts
   the loader **suspended** with `vfs-hook.dll` mapped so its `DllMain` runs
   before the loader's entry point, then resumes.
2. **Propagate to the child game process.** `skse64_loader.exe` creates
   `SkyrimSE.exe` (suspended), injects `skse64_*.dll`, and resumes it. Our DLL,
   now inside the loader, hooks process creation
   (`CreateProcessW` / `CreateProcessInternalW` / `NtCreateUserProcess`) and, when
   it sees the loader spawning `SkyrimSE.exe`, uses
   `DetourUpdateProcessWithDll` / `DetourCreateProcessWithDllEx` to map
   `vfs-hook.dll` into the **child** before it resumes. Now the game is born with
   both SKSE and our VFS active.
3. **Role detection in `DllMain` / init.** `vfs-hook.dll` ends up loaded in both
   the loader and the game. Branch on the host image name
   (`GetModuleFileNameW(NULL, …)`):
   - In `skse64_loader.exe`: install **only** the process-creation propagation
     hook. Do NOT install the file hooks or open the shared map.
   - In `SkyrimSE.exe`: install the file/dir hooks + open the shared map (current
     behavior in `dllmain.cpp` `InitThread`/`InstallHooks`).

   Skip injection entirely for any other child (Steam helpers, crash handlers).

### Notes / gotchas

- `DetourCreateProcessWithDllEx` requires the helper `withdll`-style setup; read
  the Detours samples (`samples/withdll`, `samples/traceapi`) — they show the
  exact create-suspended-inject-resume pattern and the `DetourRestoreAfterWith()`
  call that the injected DLL must make at the top of `DllMain`
  (`DLL_PROCESS_ATTACH`) so the import-table trampoline is cleaned up.
- The hook DLL must export the Detours payload marker if using the import-table
  method; the samples cover this. Alternatively use the simpler
  `DetourCreateProcessWithDllEx(..., dllPath, pfCreateProcessW)`.
- **Architecture:** SkyrimSE is x64; build the provider + DLL x64 (already are).
- **SKSE still launches normally** — we don't replace it, we ride alongside it.
  The user's `skseExe` config already points at `skse64_loader.exe`.
- **Steam:** launching `skse64_loader.exe` directly is fine (it's what SKSE users
  do); Steam DRM still kicks in via SkyrimSE.exe. If Steam relaunches and breaks
  the suspended-child chain, fall back to launching `SkyrimSE.exe` directly with
  the DLL for a loose-only (no-SKSE) test — that alone will CONFIRM the timing
  fix even if SkyUI is temporarily off.
- The current SKSE-plugin path (`vfs/hook/skse_plugin.cpp`, staging into
  `Data\SKSE\Plugins`) can stay as a fallback, but it is **insufficient for loose
  files** — don't rely on it. Consider keeping it only for users who can't use the
  launcher.
- Directory-merge caveat: even once injected early, verify the game's `Data` /
  `meshes` directory **handles are opened after** our hooks (they will be, if we're
  in before entry point). `dir_enumerator.cpp` merging only works for handles
  opened post-hook; being early fixes that.

## Where the code lives

- **`vfs/provider/main.cpp`** — currently only `OpenProcess`+`CreateRemoteThread`
  (runtime inject). Add the `--launch` mode with `DetourCreateProcessWithDllEx`.
  Detours is already linked here (see `vfs/CMakeLists.txt` `detours_static`).
- **`vfs/hook/dllmain.cpp`** — `InitThread` / `InstallHooks`. Add role detection
  (loader vs game) and the process-creation propagation hook (loader role).
- **`internal/vfs/process.go`** — `Provider.Inject*`. Add `LaunchWithDll(exe)` that
  shells `vfs-provider.exe --launch <exe> --dll <hook>`.
- **`app.go`** — `launchViaSkse` currently stages the SKSE plugin + `cmd.Start()`s
  the loader. Replace with: call the provider's `--launch` on `cfg.SkseExe` so the
  game is born hooked. (Keep `deployMap()` first — already always runs after the
  earlier fix.) `launchViaInjection` (non-SKSE) should likewise use
  `--launch <SkyrimSE.exe>`.

## Quick confirmation test before the full build (optional but recommended)

To prove the timing diagnosis with minimal code: add just the `--launch` mode to
the provider and have `app.go` launch **`SkyrimSE.exe` directly** (no SKSE) with
the DLL via `DetourCreateProcessWithDllEx`. SkyUI will be off, but if SMIM meshes
now redirect (watch the Activity feed near barrels/clutter), the early-injection
theory is confirmed and the only remaining work is the SKSE-loader child
propagation in step 2.

## Acceptance criteria

- [ ] Launching via the app starts SkyrimSE with `vfs-hook.dll` loaded before
      entry point (log shows "VFS Hook ready" *before* the first BSA open).
- [ ] In-world, `meshes\…` / `textures\…` redirect lines appear; SMIM is visibly
      active in-game.
- [ ] SKSE still loads (SkyUI works) when launching via `skse64_loader.exe`.
- [ ] The hook does nothing harmful in the loader process (role detection works).
- [ ] No regression to BSA-mod redirects (SkyUI) or to startup stability (the
      Detours thread-resume + lock fixes from earlier still hold).

## Context to read first

`docs/handoff-native-7z.md` (prior handoff style), `vfs/hook/dllmain.cpp`
(hook install + thread handling — note the "keep thread handles open until after
commit" fix), `vfs/provider/main.cpp`, `app.go` `launchViaSkse`/`launchViaInjection`,
and the project memory note `hook-injection-hang-fix.md`. The Detours source is
already vendored under the CMake build (`detours_static`); its `samples/withdll`
is the reference for `DetourCreateProcessWithDllEx`.
