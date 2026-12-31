#pragma once
#include <windows.h>
#include <winternl.h>
#include <atomic>
#include <string>
#include <vector>
#include <unordered_map>
#include <shared_mutex>

// Cached per-file info for one entry in a merged directory listing.
struct MergedEntry {
    std::wstring  name;            // just the filename (e.g. L"sky.dds")
    std::wstring  realPath;        // absolute path to the actual file/dir
    DWORD         attributes;
    LARGE_INTEGER creationTime;
    LARGE_INTEGER lastAccessTime;
    LARGE_INTEGER lastWriteTime;
    LARGE_INTEGER changeTime;
    LARGE_INTEGER endOfFile;
    LARGE_INTEGER allocationSize;
    bool          isDir;
};

// Enumeration state for one directory handle.
struct DirEnumState {
    std::vector<MergedEntry> entries;
    size_t                   position = 0;
    bool                     built    = false;
    // The Data-relative path this listing was built for. The OS recycles handle
    // values, so a cached state keyed by handle can belong to a previously-closed
    // directory; we must rebuild when the requested path no longer matches.
    std::wstring             dirRelPath;
    // The FileName filter, cached from the first query. NtQueryDirectoryFile only
    // accepts FileName on the first call after open (or RestartScan); later calls
    // pass NULL and rely on the kernel remembering it.
    std::wstring             nameFilter;
    bool                     nameFilterSet = false;
};

// ── Global tracking maps ──────────────────────────────────────────────────────

// handle -> lowercase relative path from Data root (e.g. L"textures\\landscape")
// Populated when NtCreateFile/NtOpenFile opens a directory under Data.
extern std::unordered_map<HANDLE, std::wstring> g_dataDirHandles;
extern std::shared_mutex                         g_dataDirMutex;

// Number of currently-tracked Data directory handles. This is the lock-free
// gate for the NtClose / NtQueryDirectoryFile hot paths: while it is zero (the
// entire early-startup window, before the game opens any Data directory) those
// hooks MUST NOT touch g_dataDirMutex. Taking a process-wide lock on every
// handle close while DLLs are loading under the Windows loader lock deadlocks
// the game during init.
extern std::atomic<size_t> g_trackedDirCount;

// handle -> enumeration state
extern std::unordered_map<HANDLE, DirEnumState> g_enumStates;
extern std::mutex                                g_enumMutex;

// ── Public API ────────────────────────────────────────────────────────────────

// Register a newly-opened directory handle that points to a virtual Data subdir.
void TrackDirHandle(HANDLE h, const std::wstring& relPath);

// Remove a closed handle from both maps.
void UntrackHandle(HANDLE h);

// Build or return the cached merged DirEnumState for this handle.
// dirRelPath is the lowercase relative path (e.g. L"textures\\landscape").
// Returns nullptr if unable to build (e.g. shared map not open).
DirEnumState* GetOrBuildEnumState(HANDLE realHandle,
                                  const std::wstring& dirRelPath,
                                  bool restartScan);

// Fill the caller-supplied buffer with directory entries from state.
// Returns the number of bytes written into buf, or 0 if nothing fit.
// Updates state.position.  Sets IoStatusBlock.Information.
ULONG FillDirBuffer(DirEnumState& state,
                    void*          buf,
                    ULONG          bufLen,
                    ULONG          infoClass,
                    bool           returnSingleEntry,
                    const UNICODE_STRING* fileNameFilter);
