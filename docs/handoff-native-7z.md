# Handoff: native-fast archive inspect/extract via `7z.exe`

## Goal

Mod-archive **inspection** and **extraction** are too slow because they use the
pure-Go 7z decoder (`github.com/bodgit/sevenzip`). LZMA decode in pure Go is
~10× slower than native, so:

- Inspecting SMIM's `.7z` takes ~a minute (it has to decompress part of the
  solid block just to read `fomod/ModuleConfig.xml`).
- A full SMIM install is ~3 min even after the archive-order fix.

**Make it natively fast by shelling out to `7z.exe` when present, falling back to
the existing pure-Go path when it isn't.** The user has 7-Zip installed at
`C:\Program Files\7-Zip\7z.exe`.

Target: inspect < ~3s, full SMIM install < ~30s, graceful pure-Go fallback.

## Current architecture (what exists today)

All install logic lives in `internal/modinstall/`:

- **`archive.go`** — an `archive` interface (`names() []string`, `open(name) io.ReadCloser`, `Close()`).
  Implementations: `zipArchive` (archive/zip), `sevenArchive` (bodgit/sevenzip),
  `dirArchive` (a plain directory). `openArchive(path)` routes by: directory →
  `openDir`; `.zip` → `openZip`; `.7z` → `openSeven`. Helpers: `rootPrefix`
  (single wrapper-folder detection), `writeEntry`, `safeJoin`, `uniqueDir`,
  `archiveModName`.
- **`fomod.go`** — `findFomodConfig(names)` (locates `fomod/ModuleConfig.xml`,
  case-insensitive), `fomodRoot(entry)`, `parseFomod(io.Reader)` →
  `*FomodConfig`.
- **`install.go`** — the public API the app calls:
  - `Inspect(path) (*Inspection, error)` — opens archive, finds + parses the
    FOMOD config (or marks it simple).
  - `InstallSimple(path, modsDir, prog) (string, error)` — extract everything,
    strip one wrapper folder.
  - `InstallFomod(path, modsDir, selectedIDs, prog) (string, error)` — run the
    FOMOD engine (`buildPlan` + `expandInstr`) → extract the resolved subset.
  - `InstallFolder(srcDir, modsDir, prog)` — copy a dropped folder.
  - `Progress{Phase,Message,Current,Total}` + `ProgressFunc`.

**Key fact already fixed:** both install paths now extract in **archive order**
(`a.names()` order) so the sevenzip solid-block decompressor streams instead of
re-seeking (was O(n²)). Keep that behavior in the native path too (7z handles it
natively anyway).

The app side (`app.go`):
- `ProcessDrop(path)` — routes archives **and** folders through `Inspect`; FOMOD →
  returns to frontend for the wizard, else installs immediately. Streams
  `install-progress` events via `progressEmitter(title)` (throttled ~30ms).
- `InstallSimpleArchive`, `InstallFomodArchive` — bound methods called by the
  frontend; they call the `modinstall` functions with a progress emitter.

Frontend already has the live progress card (`InstallProgressCard.tsx`) driven by
`install-progress` events — **no frontend changes needed.**

## Recommended design (minimal, reuses everything)

Add a CLI-backed fast path. The cleanest approach that reuses ALL existing
folder logic:

1. **Detect 7z once.** New `internal/modinstall/sevenz_cli.go`:
   ```go
   func sevenZipPath() string // cached; "" if not found
   ```
   Check, in order: `C:\Program Files\7-Zip\7z.exe`,
   `C:\Program Files (x86)\7-Zip\7z.exe`, `exec.LookPath("7z")`,
   registry `HKLM\SOFTWARE\7-Zip\Path` (+`7z.exe`). Cache via `sync.Once`.

2. **Fast inspect.** In `Inspect`, when the path is a `.7z`/`.zip` and 7z is
   available, avoid pure-Go entirely:
   - List names fast (metadata only, no decompress):
     `7z l -ba -slt <archive>` → parse `Path = …` blocks; treat entries with
     `Folder = -` (or no trailing-slash) as files.
   - `findFomodConfig(names)` as today.
   - If FOMOD, stream just the config to stdout and parse it:
     `7z e -so <archive> "<configEntry>"` → pipe stdout into `parseFomod`.
     (`e -so` = extract to stdout. The single small file decompresses fast.)
   - Fall back to the current `openArchive`-based inspect if 7z missing.

3. **Fast install.** When 7z is available, **extract the whole archive once to a
   temp dir natively** (one sequential pass — fast), then run the *existing*
   directory logic on that temp dir:
   ```go
   tmp, _ := os.MkdirTemp("", "sml-extract-")
   defer os.RemoveAll(tmp)
   sevenExtractAll(archive, tmp, prog)          // 7z x <archive> -o<tmp> -y
   // then reuse the dirArchive path on tmp:
   return InstallSimple(tmp, modsDir, prog)      // or InstallFomod(tmp, …, ids, prog)
   ```
   `InstallSimple`/`InstallFomod` already accept a **directory** (via
   `openDir`/`dirArchive`) and do wrapper-strip + FOMOD source→dest mapping with
   plain file copies (fast). So the native path is just: *native extract to temp,
   then run the existing engine on the temp folder.*

   - Tradeoff: this extracts unselected FOMOD options too (extra temp space — SMIM
     full is ~1–1.5 GB uncompressed, briefly). Acceptable for v1 and dead simple.
   - **Optimization (do later if needed):** extract only the resolved entries with
     an include-list file: write the resolved archive entries to a temp `.txt`,
     `7z x <archive> -o<tmp> -y -i@list.txt`, then apply the source→dest mapping.
     Avoids extracting unused options. More code; not needed for "fast enough".

4. **Wire-through.** Easiest: branch at the top of `InstallSimple`/`InstallFomod`
   (and `Inspect`): `if p := sevenZipPath(); p != "" && isArchiveFile(path) { …native… }`.
   Or branch in `app.go`'s `InstallSimpleArchive`/`InstallFomodArchive`/`ProcessDrop`.
   Prefer branching inside `modinstall` so both the bound methods and tests get it.
   Keep pure-Go as the fallback path unchanged.

## Progress reporting from 7z

The progress card wants `Current/Total` + the current file. Two options:

- **Simple/robust:** get total from `7z l` count up front; run
  `7z x … -y -bb1 -bsp0` and scan stdout — `-bb1` logs one line per file. Parse
  the file lines (modern 7-Zip prints `- <path>`; older prints `<path>`), emit
  `Progress{Phase:"extract", Message:path, Current:i, Total:total}`. **Verify the
  exact output format of the installed 7-Zip** and adjust the parse — this is the
  one fiddly bit.
- **Fallback if parsing is annoying:** show an indeterminate bar with phase
  "Extracting (7-Zip)…" and a goroutine that counts files under the temp dir every
  ~200ms for a rough Current. Less precise but trivial.

Throttle exactly like `app.go progressEmitter` already does (≤ ~30ms).

## Files to add / change

- **NEW** `internal/modinstall/sevenz_cli.go`: `sevenZipPath()`, `sevenList(archive) ([]string, error)`,
  `sevenCat(archive, entry) ([]byte, error)` (stream one entry), `sevenExtractAll(archive, dst, prog) error`.
- **EDIT** `internal/modinstall/install.go`: native branches in `Inspect`,
  `InstallSimple`, `InstallFomod`. Keep signatures identical.
- **(optional)** `internal/modinstall/archive.go`: small helper `isArchiveFile(path)`
  (true for `.zip`/`.7z`, false for dirs).
- **Tests** `internal/modinstall/sevenz_cli_test.go`: guard with
  `if sevenZipPath()=="" { t.Skip() }`. Reuse the `makeZip` helper; also test on a
  real `.7z` built with the system 7z (see existing throwaway tests in git history /
  the patterns used during dev — build a fixture with `7z a`). Assert: inspect a
  FOMOD `.7z` returns `KindFomod` quickly; install produces the right files.

## Commands reference (verify against installed 7-Zip first)

```
7z l -ba -slt <archive>                 # list (Path =, Folder =) — fast, no decompress
7z e -so <archive> "<entry>"            # one entry to stdout
7z x <archive> -o<dir> -y               # extract all, preserve paths
7z x <archive> -o<dir> -y -bb1 -bsp0    # + per-file logging for progress
7z x <archive> -o<dir> -y -i@list.txt   # extract only listed entries (optimization)
```
Quote archive/dest paths (spaces in `Program Files`, mod names). Use
`exec.Command(sevenZipPath(), "x", archive, "-o"+dir, "-y")` — note `-o` has **no
space** before the path.

## Acceptance criteria

- [ ] `Inspect` of SMIM `.7z` returns in < ~3s when 7z present.
- [ ] Full 59-option SMIM `.7z` install completes in < ~30s (was 2m56s pure-Go).
- [ ] No 7z installed → falls back to current pure-Go path, still correct.
- [ ] FOMOD wizard + `InstallProgressCard` still work (events unchanged).
- [ ] Temp dirs are always cleaned up (defer `os.RemoveAll`), including on error.
- [ ] `go test ./internal/modinstall/...` passes (CLI tests skip when 7z absent).

## Gotchas

- **Solid-block ordering** is irrelevant for native 7z full-extract (it streams),
  but the include-list optimization must still feed entries sensibly.
- **Case-insensitivity:** `findFomodConfig` already lowercases. `7z` matching on
  Windows is case-insensitive; fine.
- **`e` vs `x`:** `e` flattens paths (use for single-file-to-stdout); `x` preserves
  the tree (use for full extract).
- **stderr noise / exit codes:** 7z returns 1 for warnings, 2 for fatal. Treat 0
  and 1 (warning) as success; surface 2.
- **Don't remove the pure-Go path or the `bodgit/sevenzip` dep** — it's the
  fallback and is used by the SKSE installer (`internal/skse`) too.
- Build/run after: `wails build`, then copy `vfs-hook.dll`/`vfs-provider.exe` into
  `build/bin/` (see `Makefile`/prior pattern). The exe is at
  `build\bin\skyrim-mod-loader.exe`.

## Quick orientation for the new session

Read in this order: `internal/modinstall/install.go` (the 3 entry points),
`internal/modinstall/archive.go` (`openArchive`, `dirArchive`),
`internal/modinstall/fomod.go` (`findFomodConfig`/`parseFomod`), then
`app.go` (`ProcessDrop`, `InstallSimpleArchive`, `InstallFomodArchive`,
`progressEmitter`). The whole change is additive: a `sevenz_cli.go` plus 3 small
"if 7z available" branches that extract to a temp dir and reuse the existing
directory-based engine.
