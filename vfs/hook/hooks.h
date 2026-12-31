#pragma once
#include <windows.h>
#include <winternl.h>
#include <string>

// ── NT function pointer types ─────────────────────────────────────────────────

typedef NTSTATUS (NTAPI *PFN_NtCreateFile)(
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
    ULONG              EaLength
);

typedef NTSTATUS (NTAPI *PFN_NtOpenFile)(
    PHANDLE            FileHandle,
    ACCESS_MASK        DesiredAccess,
    POBJECT_ATTRIBUTES ObjectAttributes,
    PIO_STATUS_BLOCK   IoStatusBlock,
    ULONG              ShareAccess,
    ULONG              OpenOptions
);

typedef NTSTATUS (NTAPI *PFN_NtQueryAttributesFile)(
    POBJECT_ATTRIBUTES      ObjectAttributes,
    PVOID                   FileInformation   // -> FILE_BASIC_INFORMATION
);

typedef NTSTATUS (NTAPI *PFN_NtQueryFullAttributesFile)(
    POBJECT_ATTRIBUTES      ObjectAttributes,
    PVOID                   FileInformation   // -> FILE_NETWORK_OPEN_INFORMATION
);

typedef NTSTATUS (NTAPI *PFN_NtQueryDirectoryFile)(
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
    BOOLEAN                RestartScan
);

// NtQueryDirectoryFileEx is what FindFirstFileEx routes through on Windows 10
// 1709+ (the legacy NtQueryDirectoryFile is no longer used by the Win32 layer),
// so the engine's Data enumeration only hits this variant. RestartScan /
// ReturnSingleEntry are folded into QueryFlags (SL_RESTART_SCAN /
// SL_RETURN_SINGLE_ENTRY).
typedef NTSTATUS (NTAPI *PFN_NtQueryDirectoryFileEx)(
    HANDLE                 FileHandle,
    HANDLE                 Event,
    PIO_APC_ROUTINE        ApcRoutine,
    PVOID                  ApcContext,
    PIO_STATUS_BLOCK       IoStatusBlock,
    PVOID                  FileInformation,
    ULONG                  Length,
    FILE_INFORMATION_CLASS FileInformationClass,
    ULONG                  QueryFlags,
    PUNICODE_STRING        FileName
);

typedef NTSTATUS (NTAPI *PFN_NtClose)(HANDLE Handle);

// ── Real (original) function pointers ────────────────────────────────────────

extern PFN_NtCreateFile              g_realNtCreateFile;
extern PFN_NtOpenFile                g_realNtOpenFile;
extern PFN_NtQueryAttributesFile     g_realNtQueryAttributesFile;
extern PFN_NtQueryFullAttributesFile g_realNtQueryFullAttributesFile;
extern PFN_NtQueryDirectoryFile      g_realNtQueryDirectoryFile;
extern PFN_NtQueryDirectoryFileEx    g_realNtQueryDirectoryFileEx;
extern PFN_NtClose                   g_realNtClose;

// ── Hook functions ────────────────────────────────────────────────────────────

NTSTATUS NTAPI Hook_NtCreateFile(
    PHANDLE, ACCESS_MASK, POBJECT_ATTRIBUTES, PIO_STATUS_BLOCK,
    PLARGE_INTEGER, ULONG, ULONG, ULONG, ULONG, PVOID, ULONG);

NTSTATUS NTAPI Hook_NtOpenFile(
    PHANDLE, ACCESS_MASK, POBJECT_ATTRIBUTES, PIO_STATUS_BLOCK, ULONG, ULONG);

NTSTATUS NTAPI Hook_NtQueryAttributesFile(POBJECT_ATTRIBUTES, PVOID);
NTSTATUS NTAPI Hook_NtQueryFullAttributesFile(POBJECT_ATTRIBUTES, PVOID);

NTSTATUS NTAPI Hook_NtQueryDirectoryFile(
    HANDLE, HANDLE, PIO_APC_ROUTINE, PVOID, PIO_STATUS_BLOCK,
    PVOID, ULONG, FILE_INFORMATION_CLASS, BOOLEAN, PUNICODE_STRING, BOOLEAN);

NTSTATUS NTAPI Hook_NtQueryDirectoryFileEx(
    HANDLE, HANDLE, PIO_APC_ROUTINE, PVOID, PIO_STATUS_BLOCK,
    PVOID, ULONG, FILE_INFORMATION_CLASS, ULONG, PUNICODE_STRING);

NTSTATUS NTAPI Hook_NtClose(HANDLE);

// ── Reentrancy guard ──────────────────────────────────────────────────────────
// Prevents infinite recursion when our hook code calls Win32 functions that
// themselves invoke NT APIs we're intercepting.

extern thread_local bool tls_inHook;

// Resolve an open's target (absolute, or RootDirectory-relative under Data) to
// its Data-relative path. fullPath = absolute Win32 path; relPath = lowercase
// Data-relative (empty == the Data root). Returns true only when under Data.
// Defined in hook_file.cpp; must be called inside a HookGuard.
bool ResolveDataPath(const OBJECT_ATTRIBUTES* oa,
                     std::wstring& fullPath, std::wstring& relPath);

struct HookGuard {
    HookGuard()  { tls_inHook = true;  }
    ~HookGuard() { tls_inHook = false; }
};

// FILE_DIRECTORY_FILE flag (not always defined in user-mode headers)
#ifndef FILE_DIRECTORY_FILE
#define FILE_DIRECTORY_FILE 0x00000001
#endif

// FILE_OPEN_FOR_BACKUP_INTENT: set by CreateFileW(FILE_FLAG_BACKUP_SEMANTICS),
// which is how Win32 opens a directory handle for enumeration *without* setting
// FILE_DIRECTORY_FILE. The engine opens the Data root this way to list plugins.
#ifndef FILE_OPEN_FOR_BACKUP_INTENT
#define FILE_OPEN_FOR_BACKUP_INTENT 0x00004000
#endif

// NtQueryDirectoryFileEx QueryFlags bits (from ntifs.h; not in user headers).
#ifndef SL_RESTART_SCAN
#define SL_RESTART_SCAN        0x00000001
#endif
#ifndef SL_RETURN_SINGLE_ENTRY
#define SL_RETURN_SINGLE_ENTRY 0x00000002
#endif
