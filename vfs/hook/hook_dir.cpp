//
// NtQueryDirectoryFile + NtClose hooks
//
// NtQueryDirectoryFile: for handles we've identified as pointing to a Data
// subdirectory, return a merged view of the real directory + all mod overlays.
//
// NtClose: clean up per-handle tracking state.
//

#include "hooks.h"
#include "shared_map.h"
#include "dir_enumerator.h"
#include "log.h"
#include "../common/path_utils.h"

#ifndef STATUS_SUCCESS
#define STATUS_SUCCESS          ((NTSTATUS)0x00000000L)
#endif
#define STATUS_NO_MORE_FILES    ((NTSTATUS)0x80000006L)
#define STATUS_BUFFER_TOO_SMALL ((NTSTATUS)0xC0000023L)

// TryMergedDirQuery is the shared body for both NtQueryDirectoryFile and its
// Ex variant. If FileHandle is a tracked virtual Data directory, it produces the
// merged (real + mod overlay) listing, sets outStatus, and returns true. If the
// handle isn't ours (or the merge can't run), it returns false and the caller
// must fall through to the real syscall. The caller is responsible for the
// lock-free fast path (tls_inHook / g_trackedDirCount) before calling this.
static bool TryMergedDirQuery(HANDLE                 FileHandle,
                              PVOID                  FileInformation,
                              ULONG                  Length,
                              FILE_INFORMATION_CLASS FileInformationClass,
                              bool                   returnSingleEntry,
                              bool                   restartScan,
                              PUNICODE_STRING        FileName,
                              PIO_STATUS_BLOCK       IoStatusBlock,
                              HANDLE                 Event,
                              PIO_APC_ROUTINE        ApcRoutine,
                              PVOID                  ApcContext,
                              NTSTATUS&              outStatus)
{
    // Check if this handle is a tracked virtual Data directory. Copy out the
    // relative path and RELEASE the lock before doing anything else — never
    // hold g_dataDirMutex across the (blocking) real call. (An empty rel-path
    // is valid: it's the Data root, which we still merge.)
    bool         tracked = false;
    std::wstring dirRelPath;
    {
        std::shared_lock lock(g_dataDirMutex);
        auto it = g_dataDirHandles.find(FileHandle);
        if (it != g_dataDirHandles.end()) {
            tracked    = true;
            dirRelPath = it->second;
        }
    }
    if (!tracked) return false;

    HookGuard guard;

    if (!g_sharedMap.IsOpen()) return false;

    VfsLog(L"[NtQueryDirFile] handle=%p rel='%s' restart=%d class=%lu",
           FileHandle, dirRelPath.c_str(), (int)restartScan,
           static_cast<ULONG>(FileInformationClass));

    DirEnumState* state = GetOrBuildEnumState(FileHandle, dirRelPath, restartScan);
    if (!state) {
        VfsLog(L"[NtQueryDirFile] failed to build enum state for handle=%p, passing through", FileHandle);
        return false;
    }

    // Cache the FileName filter like the kernel does: it is honored only on the
    // first call after open (or on RestartScan); later calls pass NULL and expect
    // the previously-supplied filter to still apply.
    if (restartScan) {
        state->nameFilter.clear();
        state->nameFilterSet = false;
    }
    if (FileName && FileName->Length) {
        state->nameFilter.assign(FileName->Buffer, FileName->Length / sizeof(WCHAR));
        state->nameFilterSet = true;
    }
    UNICODE_STRING  effFilter{};
    UNICODE_STRING* effFilterPtr = nullptr;
    if (state->nameFilterSet) {
        effFilter.Buffer        = state->nameFilter.data();
        effFilter.Length        = static_cast<USHORT>(state->nameFilter.size() * sizeof(WCHAR));
        effFilter.MaximumLength = effFilter.Length;
        effFilterPtr            = &effFilter;
    }

    NTSTATUS status;
    ULONG    information = 0;

    if (state->position >= state->entries.size()) {
        status      = STATUS_NO_MORE_FILES;
        information = 0;
    } else {
        ZeroMemory(FileInformation, Length);
        ULONG written = FillDirBuffer(*state, FileInformation, Length,
                                       static_cast<ULONG>(FileInformationClass),
                                       returnSingleEntry,
                                       effFilterPtr);
        if (written == 0) {
            // Buffer too small even for one entry
            status      = STATUS_BUFFER_TOO_SMALL;
            information = 0;
        } else {
            status      = STATUS_SUCCESS;
            information = written;
        }
    }

    VfsLog(L"[NtQueryDirFile] -> status=0x%08lx info=%lu pos=%zu/%zu",
           status, information, state->position, state->entries.size());

    IoStatusBlock->Status      = status;
    IoStatusBlock->Information = information;
    if (Event) SetEvent(Event);
    if (ApcRoutine) ApcRoutine(ApcContext, IoStatusBlock, 0);
    outStatus = status;
    return true;
}

NTSTATUS NTAPI Hook_NtQueryDirectoryFile(
    HANDLE                 FileHandle,
    HANDLE                 Event,
    PIO_APC_ROUTINE        ApcRoutine,
    PVOID                  ApcContext,
    PIO_STATUS_BLOCK       IoStatusBlock,
    PVOID                  FileInformation,
    ULONG                  Length,
    FILE_INFORMATION_CLASS FileInformationClass,
    BOOLEAN                ReturnSingleEntry,
    PUNICODE_STRING        FileName,
    BOOLEAN                RestartScan)
{
    // Lock-free fast path: if no Data directory is tracked yet (all of early
    // startup), never touch g_dataDirMutex — just pass through.
    if (!tls_inHook && g_trackedDirCount.load(std::memory_order_acquire) != 0) {
        NTSTATUS status;
        if (TryMergedDirQuery(FileHandle, FileInformation, Length, FileInformationClass,
                              ReturnSingleEntry == TRUE, RestartScan == TRUE, FileName,
                              IoStatusBlock, Event, ApcRoutine, ApcContext, status)) {
            return status;
        }
    }
    return g_realNtQueryDirectoryFile(FileHandle, Event, ApcRoutine, ApcContext,
                                      IoStatusBlock, FileInformation, Length,
                                      FileInformationClass, ReturnSingleEntry,
                                      FileName, RestartScan);
}

NTSTATUS NTAPI Hook_NtQueryDirectoryFileEx(
    HANDLE                 FileHandle,
    HANDLE                 Event,
    PIO_APC_ROUTINE        ApcRoutine,
    PVOID                  ApcContext,
    PIO_STATUS_BLOCK       IoStatusBlock,
    PVOID                  FileInformation,
    ULONG                  Length,
    FILE_INFORMATION_CLASS FileInformationClass,
    ULONG                  QueryFlags,
    PUNICODE_STRING        FileName)
{
    if (!tls_inHook && g_trackedDirCount.load(std::memory_order_acquire) != 0) {
        NTSTATUS status;
        bool restartScan       = (QueryFlags & SL_RESTART_SCAN) != 0;
        bool returnSingleEntry = (QueryFlags & SL_RETURN_SINGLE_ENTRY) != 0;
        if (TryMergedDirQuery(FileHandle, FileInformation, Length, FileInformationClass,
                              returnSingleEntry, restartScan, FileName,
                              IoStatusBlock, Event, ApcRoutine, ApcContext, status)) {
            return status;
        }
    }
    return g_realNtQueryDirectoryFileEx(FileHandle, Event, ApcRoutine, ApcContext,
                                        IoStatusBlock, FileInformation, Length,
                                        FileInformationClass, QueryFlags, FileName);
}

NTSTATUS NTAPI Hook_NtClose(HANDLE Handle) {
    // Lock-free fast path: until at least one Data directory is tracked, never
    // take a lock here. NtClose runs constantly during startup while DLLs load
    // under the Windows loader lock; taking a process-wide lock in that window
    // deadlocks the game before its window ever appears.
    if (!tls_inHook && g_trackedDirCount.load(std::memory_order_acquire) > 0) {
        UntrackHandle(Handle);
    }
    return g_realNtClose(Handle);
}
