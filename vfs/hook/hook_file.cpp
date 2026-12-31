//
// NtCreateFile + NtOpenFile hooks
//
// Strategy:
//  1. Normalize the NT path to a Win32 path.
//  2. Check whether the path is under the game's Data directory.
//  3. If so, look up the virtual relative path in the shared map.
//  4. If a redirect is found, rewrite ObjectAttributes to point at the real
//     mod file and call through.  If not found, call through unchanged (the
//     real Data file, or a genuine not-found, will be the result).
//  5. If the open succeeded and was for a DIRECTORY, record the handle so
//     NtQueryDirectoryFile can merge its listing later.
//

#include "hooks.h"
#include "shared_map.h"
#include "dir_enumerator.h"
#include "log.h"
#include "../common/path_utils.h"

#include <algorithm>

thread_local bool tls_inHook = false;

PFN_NtCreateFile              g_realNtCreateFile              = nullptr;
PFN_NtOpenFile                g_realNtOpenFile                = nullptr;
PFN_NtQueryAttributesFile     g_realNtQueryAttributesFile     = nullptr;
PFN_NtQueryFullAttributesFile g_realNtQueryFullAttributesFile = nullptr;
PFN_NtQueryDirectoryFile      g_realNtQueryDirectoryFile      = nullptr;
PFN_NtQueryDirectoryFileEx    g_realNtQueryDirectoryFileEx    = nullptr;
PFN_NtClose                   g_realNtClose                   = nullptr;

// NT CreateDisposition values (winternl.h doesn't expose them all).
#define VFS_FILE_SUPERSEDE     0
#define VFS_FILE_OPEN          1
#define VFS_FILE_CREATE        2
#define VFS_FILE_OPEN_IF       3
#define VFS_FILE_OVERWRITE     4
#define VFS_FILE_OVERWRITE_IF  5

// WantsWrite reports whether a DesiredAccess mask implies the caller may modify
// file contents — the trigger for capturing the write into the overwrite dir.
static bool WantsWrite(ACCESS_MASK access) {
    return (access & (FILE_WRITE_DATA | FILE_APPEND_DATA |
                      GENERIC_WRITE | GENERIC_ALL)) != 0;
}

// DirCreateIntent reports whether a create disposition can bring a new directory
// into being, so a failed real create is worth retrying in the overwrite layer.
static bool DirCreateIntent(ULONG disposition) {
    return disposition == VFS_FILE_CREATE || disposition == VFS_FILE_OPEN_IF ||
           disposition == VFS_FILE_OVERWRITE_IF || disposition == VFS_FILE_SUPERSEDE;
}

// FileExists reports whether path is an existing regular file (not a directory).
// Must run inside a HookGuard (re-enters our query hook, which passes through).
static bool FileExists(const std::wstring& path) {
    DWORD a = GetFileAttributesW(path.c_str());
    return a != INVALID_FILE_ATTRIBUTES && !(a & FILE_ATTRIBUTE_DIRECTORY);
}

// EnsureParentDirs creates every missing parent directory of filePath.
static void EnsureParentDirs(const std::wstring& filePath) {
    size_t pos = filePath.find_last_of(L"\\/");
    if (pos == std::wstring::npos) return;
    std::wstring dir = filePath.substr(0, pos);
    // Walk from the root creating each segment (CreateDirectoryW no-ops if it
    // already exists). Skip the volume root (e.g. "C:").
    for (size_t i = 3; i <= dir.size(); ++i) {
        if (i == dir.size() || dir[i] == L'\\' || dir[i] == L'/') {
            std::wstring sub = dir.substr(0, i);
            CreateDirectoryW(sub.c_str(), nullptr);
        }
    }
}

// OrigRelFromFull returns the Data-relative portion of an absolute path with its
// original casing (ExtractDataRelPath lowercases it, but the overwrite copy
// should keep the case the caller used). fullPath is known to lie under Data.
static std::wstring OrigRelFromFull(const std::wstring& fullPath) {
    const std::wstring& data = g_sharedMap.GameDataPath();
    if (fullPath.size() > data.size() + 1)
        return fullPath.substr(data.size() + 1);
    return std::wstring{};
}

// ResolveBackingDir returns a real directory that backs a virtual Data subdir
// (lowercase rel path) so its handle can be opened for enumeration: the
// highest-priority mod that provides it, or — failing that — the overwrite dir
// when only captured output lives there.
static std::wstring ResolveBackingDir(const std::wstring& relLower) {
    std::wstring d = g_sharedMap.ResolveDir(relLower);
    if (!d.empty()) return d;
    const std::wstring& over = g_sharedMap.OverwritePath();
    if (!over.empty()) {
        std::wstring cand = over + L"\\" + relLower;
        DWORD a = GetFileAttributesW(cand.c_str());
        if (a != INVALID_FILE_ATTRIBUTES && (a & FILE_ATTRIBUTE_DIRECTORY)) return cand;
    }
    return std::wstring{};
}

// Build a redirected OBJECT_ATTRIBUTES pointing at newPath (must be \??\...).
// All other fields are copied from src.
static void MakeRedirectedObjAttr(OBJECT_ATTRIBUTES&  dst,
                                  UNICODE_STRING&      newName,
                                  std::wstring&        newPathBuf,  // storage for newPath
                                  const std::wstring&  realPath,    // Win32 absolute
                                  const OBJECT_ATTRIBUTES* src) {
    newPathBuf = L"\\??\\" + realPath;
    newName.Buffer        = newPathBuf.data();
    newName.Length        = static_cast<USHORT>(newPathBuf.size() * sizeof(WCHAR));
    newName.MaximumLength = newName.Length;

    dst.Length                   = sizeof(OBJECT_ATTRIBUTES);
    dst.RootDirectory            = nullptr;  // absolute path, no root dir
    dst.ObjectName               = &newName;
    dst.Attributes               = src->Attributes;
    dst.SecurityDescriptor       = src->SecurityDescriptor;
    dst.SecurityQualityOfService = src->SecurityQualityOfService;
}

// Resolve a RootDirectory-relative ObjectName to an absolute Win32 path by
// querying the parent handle's path. The engine opens Data files/dirs relative
// to a game-root directory handle (name = "Data\..."), which our path logic
// would otherwise miss entirely. Must run inside a HookGuard. Returns false if
// the handle can't be resolved.
static bool ResolveRelativeToHandle(HANDLE root, const std::wstring& name, std::wstring& out) {
    wchar_t buf[1024];
    DWORD n = GetFinalPathNameByHandleW(root, buf, 1024, FILE_NAME_NORMALIZED | VOLUME_NAME_DOS);
    if (n == 0 || n >= 1024) return false;
    std::wstring dir(buf, n);
    if (dir.compare(0, 4, L"\\\\?\\") == 0) dir.erase(0, 4);  // strip \\?\ prefix
    while (!dir.empty() && dir.back() == L'\\') dir.pop_back();
    std::wstring rel = name;
    std::replace(rel.begin(), rel.end(), L'/', L'\\');
    while (!rel.empty() && rel.front() == L'\\') rel.erase(0, 1);
    out = dir + L"\\" + rel;
    return true;
}

// Resolve an open's target to its Data-relative path, handling both absolute
// opens and RootDirectory-relative opens that target the Data tree. Sets
// fullPath (absolute Win32) and relPath (lowercase, empty == the Data root).
// Returns true only when the target lies under the game's Data dir. For relative
// opens it pre-filters on a "data"/"data\…" name before the handle-resolve
// syscall so unrelated relative opens stay cheap. Must run inside a HookGuard.
// (Declared in hooks.h so the query hook can share it.)
bool ResolveDataPath(const OBJECT_ATTRIBUTES* oa,
                     std::wstring& fullPath, std::wstring& relPath) {
    if (!oa || !oa->ObjectName || !oa->ObjectName->Buffer || oa->ObjectName->Length == 0)
        return false;
    if (oa->RootDirectory) {
        std::wstring name(oa->ObjectName->Buffer, oa->ObjectName->Length / sizeof(WCHAR));
        std::wstring low = name; ToLowerInPlace(low);
        if (low != L"data" && low.compare(0, 5, L"data\\") != 0) return false;
        if (!ResolveRelativeToHandle(oa->RootDirectory, name, fullPath)) return false;
    } else {
        if (!NtPathToWin32(oa->ObjectName, fullPath)) return false;
    }
    return ExtractDataRelPath(fullPath, g_sharedMap.GameDataPathLower(), relPath);
}

// Decide whether a successful open under Data should be tracked as a directory
// so NtQueryDirectoryFile(Ex) can merge its listing. FILE_DIRECTORY_FILE is
// authoritative. A backup-intent open (CreateFileW + FILE_FLAG_BACKUP_SEMANTICS,
// how Win32 opens a dir handle for enumeration) is only a directory if the
// filesystem agrees — so a regular file opened with backup intent still falls
// through to normal file redirection. The Data root (empty relPath) is always a
// directory; a mod-backed virtual dir is one even if vanilla Data lacks it.
// Must be called inside a HookGuard so GetFileAttributesW re-enters safely.
static bool OpenIsDirectory(ULONG options, const std::wstring& win32Path,
                            const std::wstring& relPath) {
    if (options & FILE_DIRECTORY_FILE) return true;
    if (!(options & FILE_OPEN_FOR_BACKUP_INTENT)) return false;
    if (relPath.empty()) return true;  // the Data root
    DWORD attrs = GetFileAttributesW(win32Path.c_str());
    if (attrs != INVALID_FILE_ATTRIBUTES && (attrs & FILE_ATTRIBUTE_DIRECTORY)) return true;
    return !ResolveBackingDir(relPath).empty();
}

// ResolveRedirectTarget decides where a non-directory file open under Data
// should actually go, in priority order:
//   1. Overwrite shadow — a file the overwrite dir already provides (so writes
//      captured this session, and any pre-existing overwrite content, win).
//   2. Write capture — a write-intent open is redirected into the overwrite dir
//      so it never touches the real game folder or a mod's source files. For an
//      in-place edit of an existing file we copy the backing file in first
//      (copy-on-write); a fresh/truncating write starts empty.
//   3. Mod redirect — a read served from the winning mod file (the original VFS
//      behavior).
// Returns true and sets 'target' (absolute Win32 path) when the open should be
// redirected. relLower is always set to the Data-relative path (lowercase) when
// the target lies under Data, so callers can log misses.
static bool ResolveRedirectTarget(const OBJECT_ATTRIBUTES* oa, ACCESS_MASK access,
                                   ULONG disposition, bool isCreate,
                                   std::wstring& target, std::wstring& relLower) {
    if (!oa || !oa->ObjectName) return false;
    if (!g_sharedMap.IsOpen()) return false;

    std::wstring win32Path;
    if (!ResolveDataPath(oa, win32Path, relLower)) return false;
    if (relLower.empty()) return false;  // the Data dir itself — don't redirect

    const std::wstring& overRoot = g_sharedMap.OverwritePath();
    if (!overRoot.empty()) {
        std::wstring relOrig = OrigRelFromFull(win32Path);
        if (!relOrig.empty()) {
            std::wstring overDest = overRoot + L"\\" + relOrig;

            // (1) Overwrite shadow.
            if (g_sharedMap.OverwriteActive() && FileExists(overDest)) {
                target = overDest;
                return true;
            }
            // (2) Write capture.
            if (WantsWrite(access)) {
                EnsureParentDirs(overDest);
                bool truncating = isCreate &&
                    (disposition == VFS_FILE_SUPERSEDE || disposition == VFS_FILE_CREATE ||
                     disposition == VFS_FILE_OVERWRITE || disposition == VFS_FILE_OVERWRITE_IF);
                if (!truncating && !FileExists(overDest)) {
                    // Seed from the backing file so an in-place edit sees content.
                    std::wstring backing = g_sharedMap.LookupFile(relLower);
                    if (backing.empty()) {
                        std::wstring realData = g_sharedMap.GameDataPath() + L"\\" + relOrig;
                        if (FileExists(realData)) backing = realData;
                    }
                    if (!backing.empty())
                        CopyFileW(backing.c_str(), overDest.c_str(), TRUE /*failIfExists*/);
                }
                g_sharedMap.MarkOverwriteActive();
                VfsLog(L"[overwrite] capture %s -> %s", relLower.c_str(), overDest.c_str());
                target = overDest;
                return true;
            }
        }
    }

    // (3) Mod redirect (read).
    std::wstring realPath = g_sharedMap.LookupFile(relLower);
    if (realPath.empty()) return false;
    target = realPath;
    return true;
}

// Try to redirect ObjectAttributes. Returns true and fills newObjAttr/newName/buf
// if a redirect was found.  relPath is set to the Data-relative path for
// tracking directory handles.
static bool TryRedirect(const OBJECT_ATTRIBUTES* oa, ACCESS_MASK access,
                        ULONG disposition, bool isCreate,
                        OBJECT_ATTRIBUTES& newObjAttr,
                        UNICODE_STRING&    newName,
                        std::wstring&      buf,
                        std::wstring&      relPath) {
    std::wstring target;
    if (!ResolveRedirectTarget(oa, access, disposition, isCreate, target, relPath))
        return false;
    MakeRedirectedObjAttr(newObjAttr, newName, buf, target, oa);
    return true;
}

NTSTATUS NTAPI Hook_NtCreateFile(
    PHANDLE            FileHandle,
    ACCESS_MASK        DesiredAccess,
    POBJECT_ATTRIBUTES ObjectAttributes,
    PIO_STATUS_BLOCK   IoStatusBlock,
    PLARGE_INTEGER     AllocationSize,
    ULONG              FileAttributes,
    ULONG              ShareAccess,
    ULONG              CreateDisposition,
    ULONG              CreateOptions,
    PVOID              EaBuffer,
    ULONG              EaLength)
{
    if (tls_inHook) {
        return g_realNtCreateFile(FileHandle, DesiredAccess, ObjectAttributes,
                                  IoStatusBlock, AllocationSize, FileAttributes,
                                  ShareAccess, CreateDisposition, CreateOptions,
                                  EaBuffer, EaLength);
    }
    HookGuard guard;

    bool isDir = (CreateOptions & FILE_DIRECTORY_FILE) != 0;
    bool dirCandidate = isDir || (CreateOptions & FILE_OPEN_FOR_BACKUP_INTENT) != 0;

    // --- Track virtual Data directory handles (incl. RootDirectory-relative) ---
    if (dirCandidate && g_sharedMap.IsOpen() && ObjectAttributes && ObjectAttributes->ObjectName) {
        std::wstring win32Path, relPath;
        if (ResolveDataPath(ObjectAttributes, win32Path, relPath) &&
            OpenIsDirectory(CreateOptions, win32Path, relPath)) {
            // Let it call through normally; track after success
            NTSTATUS st = g_realNtCreateFile(FileHandle, DesiredAccess, ObjectAttributes,
                                              IoStatusBlock, AllocationSize, FileAttributes,
                                              ShareAccess, CreateDisposition, CreateOptions,
                                              EaBuffer, EaLength);
            // If the real Data subdir doesn't exist (vanilla ships only BSAs) but
            // a mod provides it, redirect the open to a real backing mod dir so
            // the handle is valid and our enumerator can merge the listing.
            if (!NT_SUCCESS(st) && !relPath.empty()) {
                std::wstring backing = ResolveBackingDir(relPath);
                if (!backing.empty()) {
                    OBJECT_ATTRIBUTES dirOA; UNICODE_STRING dirName; std::wstring dbuf;
                    MakeRedirectedObjAttr(dirOA, dirName, dbuf, backing, ObjectAttributes);
                    st = g_realNtCreateFile(FileHandle, DesiredAccess, &dirOA,
                                            IoStatusBlock, AllocationSize, FileAttributes,
                                            ShareAccess, CreateDisposition, CreateOptions,
                                            EaBuffer, EaLength);
                    if (NT_SUCCESS(st))
                        VfsLog(L"[probe] dir-open redirect %s -> %s", relPath.c_str(), backing.c_str());
                }
            }
            // A create-intent directory open under a Data subtree that exists only
            // virtually (mod overlay, or BSA-only vanilla) has no real folder to be
            // born into, so the pass-through above returns PATH_NOT_FOUND and
            // ResolveBackingDir finds nothing (the dir doesn't exist yet). Create
            // it — parents and all — in the overwrite layer and open the handle
            // there. This is what lets behavior/LOD generators (Pandora, DynDOLOD)
            // build their output trees; file writes into them are already captured
            // to overwrite by ResolveRedirectTarget.
            if (!NT_SUCCESS(st) && !relPath.empty() && DirCreateIntent(CreateDisposition)) {
                const std::wstring& overRoot = g_sharedMap.OverwritePath();
                std::wstring relOrig = OrigRelFromFull(win32Path);
                if (!overRoot.empty() && !relOrig.empty()) {
                    std::wstring overDest = overRoot + L"\\" + relOrig;
                    EnsureParentDirs(overDest);
                    CreateDirectoryW(overDest.c_str(), nullptr);
                    OBJECT_ATTRIBUTES dirOA; UNICODE_STRING dirName; std::wstring dbuf;
                    MakeRedirectedObjAttr(dirOA, dirName, dbuf, overDest, ObjectAttributes);
                    st = g_realNtCreateFile(FileHandle, DesiredAccess, &dirOA,
                                            IoStatusBlock, AllocationSize, FileAttributes,
                                            ShareAccess, CreateDisposition, CreateOptions,
                                            EaBuffer, EaLength);
                    if (NT_SUCCESS(st)) {
                        g_sharedMap.MarkOverwriteActive();
                        VfsLog(L"[overwrite] dir-create %s -> %s", relPath.c_str(), overDest.c_str());
                    }
                }
            }
            if (NT_SUCCESS(st) && FileHandle && *FileHandle) {
                VfsLog(L"[NtCreateFile] track dir: handle=%p rel='%s'", *FileHandle, relPath.c_str());
                TrackDirHandle(*FileHandle, relPath);
            }
            return st;
        }
    }

    // --- Redirect file opens ---
    OBJECT_ATTRIBUTES newObjAttr;
    UNICODE_STRING    newName;
    std::wstring      buf, relPath;

    if (!isDir && TryRedirect(ObjectAttributes, DesiredAccess, CreateDisposition,
                              /*isCreate=*/true, newObjAttr, newName, buf, relPath)) {
        VfsLog(L"[probe] create hit  %s -> %s", relPath.c_str(), buf.c_str());
        return g_realNtCreateFile(FileHandle, DesiredAccess, &newObjAttr,
                                  IoStatusBlock, AllocationSize, FileAttributes,
                                  ShareAccess, CreateDisposition, CreateOptions,
                                  EaBuffer, EaLength);
    }
    // Diagnostic: TryRedirect leaves relPath set (lowercased) when the path was
    // under Data but had no map entry. In "relevant" mode log only misses in
    // modded namespaces; in "full" mode log every Data-relative miss.
    if (!isDir && !relPath.empty() && (g_vfsLogFull || g_sharedMap.IsModdedTopDir(relPath))) {
        VfsLog(L"[probe] create miss %s", relPath.c_str());
    }

    return g_realNtCreateFile(FileHandle, DesiredAccess, ObjectAttributes,
                              IoStatusBlock, AllocationSize, FileAttributes,
                              ShareAccess, CreateDisposition, CreateOptions,
                              EaBuffer, EaLength);
}

NTSTATUS NTAPI Hook_NtOpenFile(
    PHANDLE            FileHandle,
    ACCESS_MASK        DesiredAccess,
    POBJECT_ATTRIBUTES ObjectAttributes,
    PIO_STATUS_BLOCK   IoStatusBlock,
    ULONG              ShareAccess,
    ULONG              OpenOptions)
{
    if (tls_inHook) {
        return g_realNtOpenFile(FileHandle, DesiredAccess, ObjectAttributes,
                                IoStatusBlock, ShareAccess, OpenOptions);
    }
    HookGuard guard;

    bool isDir = (OpenOptions & FILE_DIRECTORY_FILE) != 0;
    bool dirCandidate = isDir || (OpenOptions & FILE_OPEN_FOR_BACKUP_INTENT) != 0;

    if (dirCandidate && g_sharedMap.IsOpen() && ObjectAttributes && ObjectAttributes->ObjectName) {
        std::wstring win32Path, relPath;
        if (ResolveDataPath(ObjectAttributes, win32Path, relPath) &&
            OpenIsDirectory(OpenOptions, win32Path, relPath)) {
            NTSTATUS st = g_realNtOpenFile(FileHandle, DesiredAccess, ObjectAttributes,
                                            IoStatusBlock, ShareAccess, OpenOptions);
            // Redirect to a real backing mod dir if the vanilla Data subdir is
            // BSA-only (see Hook_NtCreateFile for the rationale).
            if (!NT_SUCCESS(st) && !relPath.empty()) {
                std::wstring backing = ResolveBackingDir(relPath);
                if (!backing.empty()) {
                    OBJECT_ATTRIBUTES dirOA; UNICODE_STRING dirName; std::wstring dbuf;
                    MakeRedirectedObjAttr(dirOA, dirName, dbuf, backing, ObjectAttributes);
                    st = g_realNtOpenFile(FileHandle, DesiredAccess, &dirOA,
                                          IoStatusBlock, ShareAccess, OpenOptions);
                    if (NT_SUCCESS(st))
                        VfsLog(L"[probe] dir-open redirect %s -> %s", relPath.c_str(), backing.c_str());
                }
            }
            if (NT_SUCCESS(st) && FileHandle && *FileHandle) {
                VfsLog(L"[NtOpenFile] track dir: handle=%p rel='%s'", *FileHandle, relPath.c_str());
                TrackDirHandle(*FileHandle, relPath);
            }
            return st;
        }
    }

    OBJECT_ATTRIBUTES newObjAttr;
    UNICODE_STRING    newName;
    std::wstring      buf, relPath;

    if (!isDir && TryRedirect(ObjectAttributes, DesiredAccess, VFS_FILE_OPEN,
                              /*isCreate=*/false, newObjAttr, newName, buf, relPath)) {
        VfsLog(L"[probe] open   hit  %s -> %s", relPath.c_str(), buf.c_str());
        return g_realNtOpenFile(FileHandle, DesiredAccess, &newObjAttr,
                                IoStatusBlock, ShareAccess, OpenOptions);
    }
    if (!isDir && !relPath.empty() && (g_vfsLogFull || g_sharedMap.IsModdedTopDir(relPath))) {
        VfsLog(L"[probe] open   miss %s", relPath.c_str());
    }

    return g_realNtOpenFile(FileHandle, DesiredAccess, ObjectAttributes,
                            IoStatusBlock, ShareAccess, OpenOptions);
}
