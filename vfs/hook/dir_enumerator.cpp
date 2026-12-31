#include "dir_enumerator.h"
#include "shared_map.h"
#include "../common/path_utils.h"
#include "hooks.h"
#include "log.h"

#include <algorithm>
#include <cwctype>
#include <shlwapi.h>
#pragma comment(lib, "shlwapi.lib")

// ── NT directory info structures ─────────────────────────────────────────────
// (Not all are in winternl.h; define the ones we need.)

#pragma warning(push)
#pragma warning(disable: 4201)  // nameless struct/union

typedef struct _MY_FILE_DIRECTORY_INFORMATION {
    ULONG         NextEntryOffset;
    ULONG         FileIndex;
    LARGE_INTEGER CreationTime;
    LARGE_INTEGER LastAccessTime;
    LARGE_INTEGER LastWriteTime;
    LARGE_INTEGER ChangeTime;
    LARGE_INTEGER EndOfFile;
    LARGE_INTEGER AllocationSize;
    ULONG         FileAttributes;
    ULONG         FileNameLength;
    WCHAR         FileName[1];
} MY_FILE_DIRECTORY_INFORMATION;

typedef struct _MY_FILE_FULL_DIR_INFORMATION {
    ULONG         NextEntryOffset;
    ULONG         FileIndex;
    LARGE_INTEGER CreationTime;
    LARGE_INTEGER LastAccessTime;
    LARGE_INTEGER LastWriteTime;
    LARGE_INTEGER ChangeTime;
    LARGE_INTEGER EndOfFile;
    LARGE_INTEGER AllocationSize;
    ULONG         FileAttributes;
    ULONG         FileNameLength;
    ULONG         EaSize;
    WCHAR         FileName[1];
} MY_FILE_FULL_DIR_INFORMATION;

typedef struct _MY_FILE_BOTH_DIR_INFORMATION {
    ULONG         NextEntryOffset;
    ULONG         FileIndex;
    LARGE_INTEGER CreationTime;
    LARGE_INTEGER LastAccessTime;
    LARGE_INTEGER LastWriteTime;
    LARGE_INTEGER ChangeTime;
    LARGE_INTEGER EndOfFile;
    LARGE_INTEGER AllocationSize;
    ULONG         FileAttributes;
    ULONG         FileNameLength;
    ULONG         EaSize;
    CCHAR         ShortNameLength;
    WCHAR         ShortName[12];
    WCHAR         FileName[1];
} MY_FILE_BOTH_DIR_INFORMATION;

typedef struct _MY_FILE_NAMES_INFORMATION {
    ULONG NextEntryOffset;
    ULONG FileIndex;
    ULONG FileNameLength;
    WCHAR FileName[1];
} MY_FILE_NAMES_INFORMATION;

typedef struct _MY_FILE_ID_BOTH_DIR_INFORMATION {
    ULONG         NextEntryOffset;
    ULONG         FileIndex;
    LARGE_INTEGER CreationTime;
    LARGE_INTEGER LastAccessTime;
    LARGE_INTEGER LastWriteTime;
    LARGE_INTEGER ChangeTime;
    LARGE_INTEGER EndOfFile;
    LARGE_INTEGER AllocationSize;
    ULONG         FileAttributes;
    ULONG         FileNameLength;
    ULONG         EaSize;
    CCHAR         ShortNameLength;
    WCHAR         ShortName[12];
    LARGE_INTEGER FileId;
    WCHAR         FileName[1];
} MY_FILE_ID_BOTH_DIR_INFORMATION;

#pragma warning(pop)

#define MY_FileDirectoryInformation       1ul
#define MY_FileFullDirectoryInformation   2ul
#define MY_FileBothDirectoryInformation   3ul
#define MY_FileNamesInformation           12ul
#define MY_FileIdBothDirectoryInformation 37ul
#define MY_FileIdFullDirectoryInformation 38ul

// ── Global maps ───────────────────────────────────────────────────────────────

std::unordered_map<HANDLE, std::wstring> g_dataDirHandles;
std::shared_mutex                         g_dataDirMutex;
std::atomic<size_t>                       g_trackedDirCount{0};

std::unordered_map<HANDLE, DirEnumState> g_enumStates;
std::mutex                                g_enumMutex;

// ── Helpers ───────────────────────────────────────────────────────────────────

static inline size_t AlignUp8(size_t v) { return (v + 7u) & ~7u; }

static MergedEntry MakeMergedEntry(const std::wstring& filename,
                                   const std::wstring& absPath) {
    MergedEntry e;
    e.name     = filename;
    e.realPath = absPath;

    WIN32_FILE_ATTRIBUTE_DATA wfad = {};
    if (GetFileAttributesExW(absPath.c_str(), GetFileExInfoStandard, &wfad)) {
        e.attributes                  = wfad.dwFileAttributes;
        e.creationTime.LowPart        = wfad.ftCreationTime.dwLowDateTime;
        e.creationTime.HighPart       = wfad.ftCreationTime.dwHighDateTime;
        e.lastAccessTime.LowPart      = wfad.ftLastAccessTime.dwLowDateTime;
        e.lastAccessTime.HighPart     = wfad.ftLastAccessTime.dwHighDateTime;
        e.lastWriteTime.LowPart       = wfad.ftLastWriteTime.dwLowDateTime;
        e.lastWriteTime.HighPart      = wfad.ftLastWriteTime.dwHighDateTime;
        e.changeTime                  = e.lastWriteTime;
        e.endOfFile.LowPart           = wfad.nFileSizeLow;
        e.endOfFile.HighPart          = static_cast<LONG>(wfad.nFileSizeHigh);
        e.allocationSize.QuadPart     = AlignUp8(static_cast<size_t>(e.endOfFile.QuadPart));
        e.isDir                       = (wfad.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) != 0;
    } else {
        e.attributes = FILE_ATTRIBUTE_NORMAL;
    }
    return e;
}

// Parse FILE_BOTH_DIR_INFORMATION records out of our drain buffer into a map.
static void ParseBothDirEntries(const void* buf, ULONG bufLen,
                                 const std::wstring& dirPath,
                                 std::unordered_map<std::wstring, MergedEntry>& out) {
    if (!buf || bufLen == 0) return;
    const auto* p = static_cast<const MY_FILE_BOTH_DIR_INFORMATION*>(buf);
    for (;;) {
        std::wstring name(p->FileName, p->FileNameLength / sizeof(WCHAR));
        if (name != L"." && name != L"..") {
            std::wstring nameLower = name;
            ToLowerInPlace(nameLower);
            MergedEntry e;
            e.name                    = name;
            e.realPath                = dirPath + L"\\" + name;
            e.attributes              = p->FileAttributes;
            e.creationTime            = p->CreationTime;
            e.lastAccessTime          = p->LastAccessTime;
            e.lastWriteTime           = p->LastWriteTime;
            e.changeTime              = p->ChangeTime;
            e.endOfFile               = p->EndOfFile;
            e.allocationSize          = p->AllocationSize;
            e.isDir                   = (p->FileAttributes & FILE_ATTRIBUTE_DIRECTORY) != 0;
            out.emplace(std::move(nameLower), std::move(e));
        }
        if (p->NextEntryOffset == 0) break;
        p = reinterpret_cast<const MY_FILE_BOTH_DIR_INFORMATION*>(
                reinterpret_cast<const char*>(p) + p->NextEntryOffset);
    }
}

// Build the complete merged entry list for one directory.
static std::vector<MergedEntry> BuildMergedEntries(HANDLE realHandle,
                                                     const std::wstring& dirRelPath) {
    // Lower-keyed map so dedup is case-insensitive
    std::unordered_map<std::wstring, MergedEntry> byName;

    // ── 1. Drain the real directory (FileBothDirectoryInformation, class 3) ──
    {
        const ULONG drainBufSize = 64 * 1024;
        std::vector<uint8_t> drainBuf(drainBufSize);
        IO_STATUS_BLOCK iosb = {};
        BOOLEAN restart = TRUE;
        while (true) {
            NTSTATUS st = g_realNtQueryDirectoryFile(
                realHandle,
                nullptr, nullptr, nullptr,
                &iosb,
                drainBuf.data(), drainBufSize,
                static_cast<FILE_INFORMATION_CLASS>(MY_FileBothDirectoryInformation),
                FALSE,   // ReturnSingleEntry
                nullptr, // FileName filter
                restart
            );
            restart = FALSE;
            if (st == 0x80000006L /*STATUS_NO_MORE_FILES*/ || !NT_SUCCESS(st)) break;
            if (iosb.Information == 0) break;

            // Find the real Data path for this handle by reconstructing it
            // from the shared map's game data path + dirRelPath
            std::wstring realDir = g_sharedMap.GameDataPath();
            if (!dirRelPath.empty()) {
                realDir += L"\\" + dirRelPath;
            }
            ParseBothDirEntries(drainBuf.data(), static_cast<ULONG>(iosb.Information),
                                 realDir, byName);
        }
    }

    // ── 2. Overlay with mod directory files ──────────────────────────────────
    auto modDirs = g_sharedMap.GetModDirsForSubdir(dirRelPath);
    for (auto& modDir : modDirs) {
        // Enumerate the mod subdir using FindFirstFileW (Win32, not NT)
        std::wstring pattern = modDir + L"\\*";
        WIN32_FIND_DATAW wfd = {};
        HANDLE hFind = FindFirstFileW(pattern.c_str(), &wfd);
        if (hFind == INVALID_HANDLE_VALUE) continue;
        do {
            if (wcscmp(wfd.cFileName, L".") == 0 || wcscmp(wfd.cFileName, L"..") == 0) continue;

            std::wstring nameLower = wfd.cFileName;
            ToLowerInPlace(nameLower);

            MergedEntry e;
            e.name                     = wfd.cFileName;
            e.realPath                 = modDir + L"\\" + wfd.cFileName;
            e.attributes               = wfd.dwFileAttributes;
            e.creationTime.LowPart     = wfd.ftCreationTime.dwLowDateTime;
            e.creationTime.HighPart    = wfd.ftCreationTime.dwHighDateTime;
            e.lastAccessTime.LowPart   = wfd.ftLastAccessTime.dwLowDateTime;
            e.lastAccessTime.HighPart  = wfd.ftLastAccessTime.dwHighDateTime;
            e.lastWriteTime.LowPart    = wfd.ftLastWriteTime.dwLowDateTime;
            e.lastWriteTime.HighPart   = wfd.ftLastWriteTime.dwHighDateTime;
            e.changeTime               = e.lastWriteTime;
            e.endOfFile.LowPart        = wfd.nFileSizeLow;
            e.endOfFile.HighPart       = static_cast<LONG>(wfd.nFileSizeHigh);
            e.allocationSize.QuadPart  = AlignUp8(static_cast<size_t>(e.endOfFile.QuadPart));
            e.isDir                    = (wfd.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) != 0;

            // Insert or override (mod dirs come in priority order, first = highest)
            byName.insert_or_assign(std::move(nameLower), std::move(e));
        } while (FindNextFileW(hFind, &wfd));
        FindClose(hFind);
    }

    // ── 2.5 Overlay the overwrite dir (highest priority) ─────────────────────
    // Captured/generated files (FNIS, DynDOLOD, BodySlide output, edited plugins)
    // live here and must win over both mods and vanilla Data. Scanned live so
    // files written during this session show up immediately.
    const std::wstring& overRoot = g_sharedMap.OverwritePath();
    if (!overRoot.empty()) {
        std::wstring overDir = overRoot;
        if (!dirRelPath.empty()) overDir += L"\\" + dirRelPath;
        std::wstring pattern = overDir + L"\\*";
        WIN32_FIND_DATAW wfd = {};
        HANDLE hFind = FindFirstFileW(pattern.c_str(), &wfd);
        if (hFind != INVALID_HANDLE_VALUE) {
            do {
                if (wcscmp(wfd.cFileName, L".") == 0 || wcscmp(wfd.cFileName, L"..") == 0) continue;
                std::wstring nameLower = wfd.cFileName;
                ToLowerInPlace(nameLower);
                MergedEntry e;
                e.name                     = wfd.cFileName;
                e.realPath                 = overDir + L"\\" + wfd.cFileName;
                e.attributes               = wfd.dwFileAttributes;
                e.creationTime.LowPart     = wfd.ftCreationTime.dwLowDateTime;
                e.creationTime.HighPart    = wfd.ftCreationTime.dwHighDateTime;
                e.lastAccessTime.LowPart   = wfd.ftLastAccessTime.dwLowDateTime;
                e.lastAccessTime.HighPart  = wfd.ftLastAccessTime.dwHighDateTime;
                e.lastWriteTime.LowPart    = wfd.ftLastWriteTime.dwLowDateTime;
                e.lastWriteTime.HighPart   = wfd.ftLastWriteTime.dwHighDateTime;
                e.changeTime               = e.lastWriteTime;
                e.endOfFile.LowPart        = wfd.nFileSizeLow;
                e.endOfFile.HighPart       = static_cast<LONG>(wfd.nFileSizeHigh);
                e.allocationSize.QuadPart  = AlignUp8(static_cast<size_t>(e.endOfFile.QuadPart));
                e.isDir                    = (wfd.dwFileAttributes & FILE_ATTRIBUTE_DIRECTORY) != 0;
                byName.insert_or_assign(std::move(nameLower), std::move(e));
            } while (FindNextFileW(hFind, &wfd));
            FindClose(hFind);
        }
    }

    // ── 3. Flatten to vector ──────────────────────────────────────────────────
    std::vector<MergedEntry> result;
    result.reserve(byName.size());
    for (auto& kv : byName) result.push_back(std::move(kv.second));

    // Stable alphabetical sort (consistent across calls)
    std::sort(result.begin(), result.end(),
              [](const MergedEntry& a, const MergedEntry& b) {
                  return _wcsicmp(a.name.c_str(), b.name.c_str()) < 0;
              });
    return result;
}

// ── Public API ────────────────────────────────────────────────────────────────

void TrackDirHandle(HANDLE h, const std::wstring& relPath) {
    std::unique_lock lock(g_dataDirMutex);
    auto res = g_dataDirHandles.insert_or_assign(h, relPath);
    if (res.second) {
        g_trackedDirCount.fetch_add(1, std::memory_order_release);
    }
}

void UntrackHandle(HANDLE h) {
    {
        std::unique_lock lock(g_dataDirMutex);
        if (g_dataDirHandles.erase(h) > 0) {
            g_trackedDirCount.fetch_sub(1, std::memory_order_release);
        }
    }
    {
        std::lock_guard lock(g_enumMutex);
        g_enumStates.erase(h);
    }
}

DirEnumState* GetOrBuildEnumState(HANDLE realHandle,
                                   const std::wstring& dirRelPath,
                                   bool restartScan) {
    // Fast path: already built, not restarting, AND built for THIS directory —
    // return under a brief lock. The path check guards against handle-value
    // reuse: the OS can hand a recycled handle to a different Data subdir, and a
    // stale cached listing (e.g. survived an early-startup NtClose that skipped
    // cleanup) would otherwise be served for the wrong directory.
    {
        std::lock_guard lock(g_enumMutex);
        auto it = g_enumStates.find(realHandle);
        if (it != g_enumStates.end() && it->second.built && !restartScan &&
            it->second.dirRelPath == dirRelPath) {
            return &it->second;
        }
    }

    // Build the merged listing WITHOUT holding g_enumMutex: BuildMergedEntries
    // performs real (blocking) directory I/O, and holding a global lock across
    // it can deadlock against an NtClose arriving under the loader lock.
    std::vector<MergedEntry> entries = BuildMergedEntries(realHandle, dirRelPath);

    std::lock_guard lock(g_enumMutex);
    auto& state      = g_enumStates[realHandle];
    state.entries    = std::move(entries);
    state.position   = 0;
    state.built      = true;
    state.dirRelPath = dirRelPath;
    return &state;
}

// ── Buffer filling ────────────────────────────────────────────────────────────

static size_t CalcEntrySize(ULONG cls, const MergedEntry& e) {
    ULONG nameBytes = static_cast<ULONG>(e.name.size() * sizeof(WCHAR));
    size_t base;
    switch (cls) {
    case MY_FileDirectoryInformation:
        base = FIELD_OFFSET(MY_FILE_DIRECTORY_INFORMATION, FileName); break;
    case MY_FileFullDirectoryInformation:
        base = FIELD_OFFSET(MY_FILE_FULL_DIR_INFORMATION, FileName); break;
    case MY_FileBothDirectoryInformation:
        base = FIELD_OFFSET(MY_FILE_BOTH_DIR_INFORMATION, FileName); break;
    case MY_FileNamesInformation:
        base = FIELD_OFFSET(MY_FILE_NAMES_INFORMATION, FileName); break;
    case MY_FileIdBothDirectoryInformation:
        base = FIELD_OFFSET(MY_FILE_ID_BOTH_DIR_INFORMATION, FileName); break;
    default:
        return 0;
    }
    return AlignUp8(base + nameBytes);
}

static void WriteEntry(uint8_t* buf, ULONG cls, const MergedEntry& e, ULONG nextOff) {
    ULONG nameBytes = static_cast<ULONG>(e.name.size() * sizeof(WCHAR));

    switch (cls) {
    case MY_FileDirectoryInformation: {
        auto* p = reinterpret_cast<MY_FILE_DIRECTORY_INFORMATION*>(buf);
        p->NextEntryOffset = nextOff;
        p->FileIndex       = 0;
        p->CreationTime    = e.creationTime;
        p->LastAccessTime  = e.lastAccessTime;
        p->LastWriteTime   = e.lastWriteTime;
        p->ChangeTime      = e.changeTime;
        p->EndOfFile       = e.endOfFile;
        p->AllocationSize  = e.allocationSize;
        p->FileAttributes  = e.attributes;
        p->FileNameLength  = nameBytes;
        memcpy(p->FileName, e.name.data(), nameBytes);
        break;
    }
    case MY_FileFullDirectoryInformation: {
        auto* p = reinterpret_cast<MY_FILE_FULL_DIR_INFORMATION*>(buf);
        p->NextEntryOffset = nextOff;
        p->FileIndex       = 0;
        p->CreationTime    = e.creationTime;
        p->LastAccessTime  = e.lastAccessTime;
        p->LastWriteTime   = e.lastWriteTime;
        p->ChangeTime      = e.changeTime;
        p->EndOfFile       = e.endOfFile;
        p->AllocationSize  = e.allocationSize;
        p->FileAttributes  = e.attributes;
        p->FileNameLength  = nameBytes;
        p->EaSize          = 0;
        memcpy(p->FileName, e.name.data(), nameBytes);
        break;
    }
    case MY_FileBothDirectoryInformation: {
        auto* p = reinterpret_cast<MY_FILE_BOTH_DIR_INFORMATION*>(buf);
        p->NextEntryOffset  = nextOff;
        p->FileIndex        = 0;
        p->CreationTime     = e.creationTime;
        p->LastAccessTime   = e.lastAccessTime;
        p->LastWriteTime    = e.lastWriteTime;
        p->ChangeTime       = e.changeTime;
        p->EndOfFile        = e.endOfFile;
        p->AllocationSize   = e.allocationSize;
        p->FileAttributes   = e.attributes;
        p->FileNameLength   = nameBytes;
        p->EaSize           = 0;
        p->ShortNameLength  = 0;
        memset(p->ShortName, 0, sizeof(p->ShortName));
        memcpy(p->FileName, e.name.data(), nameBytes);
        break;
    }
    case MY_FileNamesInformation: {
        auto* p = reinterpret_cast<MY_FILE_NAMES_INFORMATION*>(buf);
        p->NextEntryOffset = nextOff;
        p->FileIndex       = 0;
        p->FileNameLength  = nameBytes;
        memcpy(p->FileName, e.name.data(), nameBytes);
        break;
    }
    case MY_FileIdBothDirectoryInformation: {
        auto* p = reinterpret_cast<MY_FILE_ID_BOTH_DIR_INFORMATION*>(buf);
        p->NextEntryOffset  = nextOff;
        p->FileIndex        = 0;
        p->CreationTime     = e.creationTime;
        p->LastAccessTime   = e.lastAccessTime;
        p->LastWriteTime    = e.lastWriteTime;
        p->ChangeTime       = e.changeTime;
        p->EndOfFile        = e.endOfFile;
        p->AllocationSize   = e.allocationSize;
        p->FileAttributes   = e.attributes;
        p->FileNameLength   = nameBytes;
        p->EaSize           = 0;
        p->ShortNameLength  = 0;
        memset(p->ShortName, 0, sizeof(p->ShortName));
        p->FileId.QuadPart  = 0;
        memcpy(p->FileName, e.name.data(), nameBytes);
        break;
    }
    default:
        break;
    }
}

// NtQueryDirectoryFile filters use NT-namespace expressions, where the Win32
// layer has already translated `*.dll`-style patterns into ones containing theYeah
// DOS wildcards DOS_STAR (`<`), DOS_QM (`>`) and DOS_DOT (`"`). PathMatchSpecW
// only understands `*`/`?` and treats those as literals, so it rejects every
// name (e.g. a `*.dll` scan, sent as `<.dll`, matched nothing — SKSE then saw
// zero plugins). Match with the same routine the kernel uses instead.
typedef BOOLEAN(NTAPI* RtlIsNameInExpression_t)(PUNICODE_STRING, PUNICODE_STRING,
                                                BOOLEAN, PWCH);

static RtlIsNameInExpression_t GetRtlIsNameInExpression() {
    static RtlIsNameInExpression_t fn = []() -> RtlIsNameInExpression_t {
        HMODULE h = GetModuleHandleW(L"ntdll.dll");
        return h ? reinterpret_cast<RtlIsNameInExpression_t>(
                       GetProcAddress(h, "RtlIsNameInExpression"))
                 : nullptr;
    }();
    return fn;
}

static bool MatchesFilter(const MergedEntry& e, const UNICODE_STRING* filter) {
    if (!filter || filter->Length == 0) return true;
    std::wstring pat(filter->Buffer, filter->Length / sizeof(WCHAR));
    if (pat == L"*" || pat == L"*.*") return true; // common match-all fast path

    if (auto fn = GetRtlIsNameInExpression()) {
        // RtlIsNameInExpression upcases Name internally when IgnoreCase is TRUE,
        // but requires the Expression to be supplied already upcased.
        std::wstring expr = pat;
        for (auto& c : expr) c = towupper(c);
        std::wstring name = e.name;
        UNICODE_STRING exprUS{static_cast<USHORT>(expr.size() * sizeof(WCHAR)),
                              static_cast<USHORT>(expr.size() * sizeof(WCHAR)),
                              expr.data()};
        UNICODE_STRING nameUS{static_cast<USHORT>(name.size() * sizeof(WCHAR)),
                              static_cast<USHORT>(name.size() * sizeof(WCHAR)),
                              name.data()};
        return fn(&exprUS, &nameUS, TRUE, nullptr) != FALSE;
    }
    // Fallback (should never hit): PathMatchSpecW, no DOS-wildcard support.
    return PathMatchSpecW(e.name.c_str(), pat.c_str()) != FALSE;
}

ULONG FillDirBuffer(DirEnumState& state,
                    void*          buf,
                    ULONG          bufLen,
                    ULONG          infoClass,
                    bool           returnSingleEntry,
                    const UNICODE_STRING* fileNameFilter) {
    auto* out     = static_cast<uint8_t*>(buf);
    ULONG written = 0;
    uint8_t* prevBase = nullptr;
    ULONG    prevSize  = 0;

    while (state.position < state.entries.size()) {
        const auto& e = state.entries[state.position];

        if (!MatchesFilter(e, fileNameFilter)) {
            ++state.position;
            continue;
        }

        size_t sz = CalcEntrySize(infoClass, e);
        if (sz == 0) { ++state.position; continue; } // unsupported class

        if (written + sz > bufLen) break;

        // Write this entry with NextEntryOffset = 0 (we'll fix it up if needed)
        WriteEntry(out + written, infoClass, e, 0);

        // Fix up the previous entry's NextEntryOffset to point here
        if (prevBase) {
            ULONG dist = static_cast<ULONG>((out + written) - prevBase); 
            *reinterpret_cast<ULONG*>(prevBase) = dist; // NextEntryOffset is always first field
        }

        prevBase = out + written;
        prevSize  = static_cast<ULONG>(sz);
        written  += static_cast<ULONG>(sz);
        ++state.position;

        if (returnSingleEntry) break;
    }

    return written;
}
