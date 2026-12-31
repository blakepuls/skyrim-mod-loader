//
// vfs-hook.dll — entry point
//
// DLL_PROCESS_ATTACH:
//   - In skse64_loader.exe, installs CreateProcess hooks that propagate this DLL
//     into SkyrimSE.exe before the game resumes.
//   - In SkyrimSE.exe, opens the shared memory map and installs file hooks before
//     the game entry point runs.
//   - In an external tool (LOOT, xEdit, DynDOLOD, …), installs the same file
//     hooks AND CreateProcess hooks, so any x64 child the tool spawns (e.g.
//     DynDOLOD launching LODGenx64Win10.exe) inherits the VFS and sees the same
//     merged Data tree — without which the child finds none of the modded assets.
// DLL_PROCESS_DETACH: removes hooks cleanly.
//

#include <windows.h>
#include <tlhelp32.h>
#include <detours.h>

#include "hooks.h"
#include "shared_map.h"
#include "log.h"

#include <cstdio>
#include <cctype>
#include <cwctype>
#include <cstring>
#include <mutex>
#include <share.h>
#include <string>
#include <vector>

static FILE*      g_log     = nullptr;
static std::mutex g_logMutex;
bool              g_vfsLogFull = false;
static HMODULE    g_hSelf   = nullptr;
static wchar_t    g_selfPathW[MAX_PATH] = {};
static char       g_selfPathA[MAX_PATH] = {};
static bool       g_fileHooksInstalled = false;
static bool       g_processHooksInstalled = false;

enum class HostRole {
    Game,
    SkseLoader,
    Tool,   // external modding tool (LOOT, xEdit, PGPatcher, …): file hooks, like Game
    Other,
};

// The role of THIS process, set once in InitializeForRole. Read by the
// CreateProcess hooks to decide child-propagation policy (see ShouldPropagateW).
static HostRole g_hostRole = HostRole::Other;

using PFN_CreateProcessW = BOOL (WINAPI *)(
    LPCWSTR, LPWSTR, LPSECURITY_ATTRIBUTES, LPSECURITY_ATTRIBUTES,
    BOOL, DWORD, LPVOID, LPCWSTR, LPSTARTUPINFOW, LPPROCESS_INFORMATION);

using PFN_CreateProcessA = BOOL (WINAPI *)(
    LPCSTR, LPSTR, LPSECURITY_ATTRIBUTES, LPSECURITY_ATTRIBUTES,
    BOOL, DWORD, LPVOID, LPCSTR, LPSTARTUPINFOA, LPPROCESS_INFORMATION);

static PFN_CreateProcessW g_realCreateProcessW = CreateProcessW;
static PFN_CreateProcessA g_realCreateProcessA = CreateProcessA;

void VfsLog(const wchar_t* fmt, ...) {
    std::lock_guard<std::mutex> lock(g_logMutex);
    if (!g_log) return;
    va_list args;
    va_start(args, fmt);
    vfwprintf(g_log, fmt, args);
    va_end(args);
    fwprintf(g_log, L"\n");
    fflush(g_log);
}

static std::wstring BaseNameW(const std::wstring& path) {
    size_t slash = path.find_last_of(L"\\/");
    if (slash == std::wstring::npos) return path;
    return path.substr(slash + 1);
}

static std::string BaseNameA(const std::string& path) {
    size_t slash = path.find_last_of("\\/");
    if (slash == std::string::npos) return path;
    return path.substr(slash + 1);
}

static bool EqualsIgnoreCaseW(const std::wstring& a, const wchar_t* b) {
    size_t len = wcslen(b);
    if (a.size() != len) return false;
    for (size_t i = 0; i < len; ++i) {
        if (towlower(a[i]) != towlower(b[i])) return false;
    }
    return true;
}

static bool EqualsIgnoreCaseA(const std::string& a, const char* b) {
    size_t len = strlen(b);
    if (a.size() != len) return false;
    for (size_t i = 0; i < len; ++i) {
        unsigned char ca = static_cast<unsigned char>(a[i]);
        unsigned char cb = static_cast<unsigned char>(b[i]);
        if (tolower(ca) != tolower(cb)) return false;
    }
    return true;
}

static std::wstring FirstCommandTokenW(const wchar_t* commandLine) {
    if (!commandLine) return L"";
    const wchar_t* p = commandLine;
    while (*p && iswspace(*p)) ++p;
    if (*p == L'"') {
        const wchar_t* start = ++p;
        while (*p && *p != L'"') ++p;
        return std::wstring(start, p);
    }
    const wchar_t* start = p;
    while (*p && !iswspace(*p)) ++p;
    return std::wstring(start, p);
}

static std::string FirstCommandTokenA(const char* commandLine) {
    if (!commandLine) return std::string{};
    const char* p = commandLine;
    while (*p && isspace(static_cast<unsigned char>(*p))) ++p;
    if (*p == '"') {
        const char* start = ++p;
        while (*p && *p != '"') ++p;
        return std::string(start, p);
    }
    const char* start = p;
    while (*p && !isspace(static_cast<unsigned char>(*p))) ++p;
    return std::string(start, p);
}

static bool IsSkyrimChildW(LPCWSTR applicationName, LPCWSTR commandLine) {
    std::wstring candidate = applicationName && *applicationName
        ? std::wstring(applicationName)
        : FirstCommandTokenW(commandLine);
    return EqualsIgnoreCaseW(BaseNameW(candidate), L"SkyrimSE.exe");
}

static bool IsSkyrimChildA(LPCSTR applicationName, LPCSTR commandLine) {
    std::string candidate = applicationName && *applicationName
        ? std::string(applicationName)
        : FirstCommandTokenA(commandLine);
    return EqualsIgnoreCaseA(BaseNameA(candidate), "SkyrimSE.exe");
}

static std::wstring WidenA(const char* s) {
    if (!s || !*s) return L"";
    int n = MultiByteToWideChar(CP_ACP, 0, s, -1, nullptr, 0);
    if (n <= 1) return L"";
    std::wstring w(static_cast<size_t>(n - 1), L'\0');
    MultiByteToWideChar(CP_ACP, 0, s, -1, &w[0], n);
    return w;
}

// IsX64Image reports whether the PE file at path is an AMD64 (x64) image. Hook
// propagation is gated on this: injecting our x64 DLL into a 32-bit child makes
// DetourCreateProcessWithDllEx fail and leaves the spawn broken, so a child we
// can't confirm is x64 is launched normally (unhooked) instead. Best-effort —
// any open/read/parse error returns false (treated as "don't propagate").
static bool IsX64Image(const std::wstring& path) {
    HANDLE h = CreateFileW(path.c_str(), GENERIC_READ,
                           FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE,
                           nullptr, OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, nullptr);
    if (h == INVALID_HANDLE_VALUE) return false;
    bool isX64 = false;
    IMAGE_DOS_HEADER dos{};
    DWORD read = 0;
    if (ReadFile(h, &dos, sizeof(dos), &read, nullptr) && read == sizeof(dos) &&
        dos.e_magic == IMAGE_DOS_SIGNATURE &&
        SetFilePointer(h, dos.e_lfanew, nullptr, FILE_BEGIN) != INVALID_SET_FILE_POINTER) {
        struct { DWORD Signature; IMAGE_FILE_HEADER FileHeader; } nt{};
        if (ReadFile(h, &nt, sizeof(nt), &read, nullptr) && read == sizeof(nt) &&
            nt.Signature == IMAGE_NT_SIGNATURE) {
            isX64 = (nt.FileHeader.Machine == IMAGE_FILE_MACHINE_AMD64);
        }
    }
    CloseHandle(h);
    return isX64;
}

// ResolveChildExeW turns the (appName, commandLine, currentDir) a CreateProcess
// call carries into an absolute path to the child executable, so its bitness can
// be checked. An explicit application name wins, else the first command-line
// token; a bare/relative name is resolved against the child's working directory
// and then via SearchPath (PATH + implicit .exe). Returns "" if unresolvable.
static std::wstring ResolveChildExeW(LPCWSTR appName, LPCWSTR cmdLine, LPCWSTR curDir) {
    std::wstring cand = (appName && *appName) ? std::wstring(appName)
                                              : FirstCommandTokenW(cmdLine);
    if (cand.empty()) return L"";
    if (GetFileAttributesW(cand.c_str()) != INVALID_FILE_ATTRIBUTES) return cand;
    if (curDir && *curDir) {
        std::wstring joined(curDir);
        if (joined.back() != L'\\' && joined.back() != L'/') joined += L'\\';
        joined += cand;
        if (GetFileAttributesW(joined.c_str()) != INVALID_FILE_ATTRIBUTES) return joined;
    }
    wchar_t resolved[MAX_PATH] = {};
    if (SearchPathW(nullptr, cand.c_str(), L".exe", MAX_PATH, resolved, nullptr) > 0)
        return resolved;
    return L"";
}

// ShouldPropagateW decides whether a child gets the VFS hook, and (on yes) hands
// back the resolved exe path for logging.
//   - skse loader: only the SkyrimSE.exe it exists to launch.
//   - tool: every x64 descendant, mirroring USVFS — helper processes a tool
//     spawns (DynDOLOD's LODGenx64Win10.exe, xEdit subprocesses, …) must run in
//     the same merged Data tree as their parent or they find no modded assets.
//     Non-x64 / unresolvable children are left unhooked so their spawn is safe.
//   - game/other: never (the game's DLL arrives via the skse-loader path).
static bool ShouldPropagateW(LPCWSTR appName, LPCWSTR cmdLine, LPCWSTR curDir,
                             std::wstring* resolvedOut) {
    if (!g_selfPathA[0]) return false;
    if (g_hostRole == HostRole::SkseLoader) {
        if (!IsSkyrimChildW(appName, cmdLine)) return false;
        if (resolvedOut) *resolvedOut = (appName && *appName)
            ? std::wstring(appName) : FirstCommandTokenW(cmdLine);
        return true;
    }
    if (g_hostRole != HostRole::Tool)
        return false;
    std::wstring exe = ResolveChildExeW(appName, cmdLine, curDir);
    if (exe.empty() || !IsX64Image(exe)) return false;
    if (resolvedOut) *resolvedOut = exe;
    return true;
}

static bool ShouldPropagateA(LPCSTR appName, LPCSTR cmdLine, LPCSTR curDir) {
    if (!g_selfPathA[0]) return false;
    if (g_hostRole == HostRole::SkseLoader)
        return IsSkyrimChildA(appName, cmdLine);
    if (g_hostRole != HostRole::Tool)
        return false;
    std::wstring wApp = WidenA(appName), wCmd = WidenA(cmdLine), wDir = WidenA(curDir);
    std::wstring exe = ResolveChildExeW(wApp.empty() ? nullptr : wApp.c_str(),
                                        wCmd.empty() ? nullptr : wCmd.c_str(),
                                        wDir.empty() ? nullptr : wDir.c_str());
    return !exe.empty() && IsX64Image(exe);
}

static HostRole DetectHostRole(wchar_t exePath[MAX_PATH]) {
    GetModuleFileNameW(nullptr, exePath, MAX_PATH);
    std::wstring exeName = BaseNameW(exePath);
    if (EqualsIgnoreCaseW(exeName, L"SkyrimSE.exe")) return HostRole::Game;
    if (EqualsIgnoreCaseW(exeName, L"skse64_loader.exe")) return HostRole::SkseLoader;
    // Any other process carrying this DLL was deliberately launched by the
    // provider as an external modding tool (LOOT, xEdit, PGPatcher, …): the DLL
    // is only ever injected into processes we launch, and propagation is limited
    // to SkyrimSE children (see Hook_CreateProcess*), so "anything else" is always
    // an intended tool that must see the same merged Data tree the game does.
    return HostRole::Tool;
}

static bool OpenLog(HostRole role) {
    wchar_t tempDir[MAX_PATH];
    GetTempPathW(MAX_PATH, tempDir);

    wchar_t logPath[MAX_PATH];
    const wchar_t* fileName =
        role == HostRole::SkseLoader ? L"vfs-hook-loader.log"
        : role == HostRole::Tool     ? L"vfs-hook-tool.log"
        : L"vfs-hook.log";
    swprintf_s(logPath, L"%s%s", tempDir, fileName);

    std::lock_guard<std::mutex> lock(g_logMutex);
    if (g_log) return true;
    // _SH_DENYNO so the mod manager can tail the game log while Skyrim runs.
    g_log = _wfsopen(logPath, L"w, ccs=UTF-8", _SH_DENYNO);
    return g_log != nullptr;
}

// Enlist all threads except the current one for the Detours transaction, and
// RETURN their handles. Detours suspends each enlisted thread during the commit
// and resumes it afterwards, so the handle MUST stay open until commit returns.
// (Closing it early — and letting the OS reuse the handle value under load —
// leaves the threads permanently suspended, freezing the whole process.)
static std::vector<HANDLE> EnlistAllThreads() {
    std::vector<HANDLE> handles;
    DWORD  selfId = GetCurrentThreadId();
    HANDLE snap   = CreateToolhelp32Snapshot(TH32CS_SNAPTHREAD, 0);
    if (snap == INVALID_HANDLE_VALUE) return handles;

    THREADENTRY32 te = { sizeof(te) };
    if (Thread32First(snap, &te)) {
        do {
            if (te.th32OwnerProcessID != GetCurrentProcessId()) continue;
            if (te.th32ThreadID == selfId) continue;
            HANDLE ht = OpenThread(THREAD_SUSPEND_RESUME | THREAD_GET_CONTEXT | THREAD_SET_CONTEXT,
                                   FALSE, te.th32ThreadID);
            if (ht) {
                DetourUpdateThread(ht);
                handles.push_back(ht);  // keep open until after the commit
            }
        } while (Thread32Next(snap, &te));
    }
    CloseHandle(snap);
    return handles;
}

static void InstallHooks() {
    if (g_fileHooksInstalled) return;

    HMODULE ntdll = GetModuleHandleW(L"ntdll.dll");

    g_realNtCreateFile = reinterpret_cast<PFN_NtCreateFile>(
        GetProcAddress(ntdll, "NtCreateFile"));
    g_realNtOpenFile = reinterpret_cast<PFN_NtOpenFile>(
        GetProcAddress(ntdll, "NtOpenFile"));
    g_realNtQueryAttributesFile = reinterpret_cast<PFN_NtQueryAttributesFile>(
        GetProcAddress(ntdll, "NtQueryAttributesFile"));
    g_realNtQueryFullAttributesFile = reinterpret_cast<PFN_NtQueryFullAttributesFile>(
        GetProcAddress(ntdll, "NtQueryFullAttributesFile"));
    g_realNtQueryDirectoryFile = reinterpret_cast<PFN_NtQueryDirectoryFile>(
        GetProcAddress(ntdll, "NtQueryDirectoryFile"));
    g_realNtQueryDirectoryFileEx = reinterpret_cast<PFN_NtQueryDirectoryFileEx>(
        GetProcAddress(ntdll, "NtQueryDirectoryFileEx"));
    g_realNtClose = reinterpret_cast<PFN_NtClose>(
        GetProcAddress(ntdll, "NtClose"));

    DetourTransactionBegin();
    std::vector<HANDLE> threads = EnlistAllThreads();
    if (g_realNtCreateFile)              DetourAttach(reinterpret_cast<PVOID*>(&g_realNtCreateFile),              Hook_NtCreateFile);
    if (g_realNtOpenFile)                DetourAttach(reinterpret_cast<PVOID*>(&g_realNtOpenFile),                Hook_NtOpenFile);
    if (g_realNtQueryAttributesFile)     DetourAttach(reinterpret_cast<PVOID*>(&g_realNtQueryAttributesFile),     Hook_NtQueryAttributesFile);
    if (g_realNtQueryFullAttributesFile) DetourAttach(reinterpret_cast<PVOID*>(&g_realNtQueryFullAttributesFile), Hook_NtQueryFullAttributesFile);
    if (g_realNtQueryDirectoryFile)      DetourAttach(reinterpret_cast<PVOID*>(&g_realNtQueryDirectoryFile),      Hook_NtQueryDirectoryFile);
    if (g_realNtQueryDirectoryFileEx)    DetourAttach(reinterpret_cast<PVOID*>(&g_realNtQueryDirectoryFileEx),    Hook_NtQueryDirectoryFileEx);
    if (g_realNtClose)                   DetourAttach(reinterpret_cast<PVOID*>(&g_realNtClose),                   Hook_NtClose);
    LONG err = DetourTransactionCommit();

    // Safe to release the thread handles now that the commit has resumed them.
    for (HANDLE h : threads) CloseHandle(h);

    VfsLog(L"DetourTransactionCommit: %ld (%s)", err, err == NO_ERROR ? L"OK" : L"FAILED");
    g_fileHooksInstalled = (err == NO_ERROR);
}

static void RemoveHooks() {
    if (!g_fileHooksInstalled) return;

    DetourTransactionBegin();
    DetourUpdateThread(GetCurrentThread());
    if (g_realNtCreateFile)              DetourDetach(reinterpret_cast<PVOID*>(&g_realNtCreateFile),              Hook_NtCreateFile);
    if (g_realNtOpenFile)                DetourDetach(reinterpret_cast<PVOID*>(&g_realNtOpenFile),                Hook_NtOpenFile);
    if (g_realNtQueryAttributesFile)     DetourDetach(reinterpret_cast<PVOID*>(&g_realNtQueryAttributesFile),     Hook_NtQueryAttributesFile);
    if (g_realNtQueryFullAttributesFile) DetourDetach(reinterpret_cast<PVOID*>(&g_realNtQueryFullAttributesFile), Hook_NtQueryFullAttributesFile);
    if (g_realNtQueryDirectoryFile)      DetourDetach(reinterpret_cast<PVOID*>(&g_realNtQueryDirectoryFile),      Hook_NtQueryDirectoryFile);
    if (g_realNtQueryDirectoryFileEx)    DetourDetach(reinterpret_cast<PVOID*>(&g_realNtQueryDirectoryFileEx),    Hook_NtQueryDirectoryFileEx);
    if (g_realNtClose)                   DetourDetach(reinterpret_cast<PVOID*>(&g_realNtClose),                   Hook_NtClose);
    DetourTransactionCommit();
    g_fileHooksInstalled = false;
}

static BOOL WINAPI Hook_CreateProcessW(
    LPCWSTR lpApplicationName,
    LPWSTR lpCommandLine,
    LPSECURITY_ATTRIBUTES lpProcessAttributes,
    LPSECURITY_ATTRIBUTES lpThreadAttributes,
    BOOL bInheritHandles,
    DWORD dwCreationFlags,
    LPVOID lpEnvironment,
    LPCWSTR lpCurrentDirectory,
    LPSTARTUPINFOW lpStartupInfo,
    LPPROCESS_INFORMATION lpProcessInformation)
{
    std::wstring child;
    if (ShouldPropagateW(lpApplicationName, lpCommandLine, lpCurrentDirectory, &child)) {
        VfsLog(L"[CreateProcessW] propagating VFS hook to child: %s", child.c_str());

        BOOL ok = DetourCreateProcessWithDllExW(
            lpApplicationName,
            lpCommandLine,
            lpProcessAttributes,
            lpThreadAttributes,
            bInheritHandles,
            dwCreationFlags,
            lpEnvironment,
            lpCurrentDirectory,
            lpStartupInfo,
            lpProcessInformation,
            g_selfPathA,
            g_realCreateProcessW
        );
        if (!ok) {
            VfsLog(L"[CreateProcessW] DetourCreateProcessWithDllExW failed: %lu", GetLastError());
        }
        return ok;
    }

    return g_realCreateProcessW(
        lpApplicationName,
        lpCommandLine,
        lpProcessAttributes,
        lpThreadAttributes,
        bInheritHandles,
        dwCreationFlags,
        lpEnvironment,
        lpCurrentDirectory,
        lpStartupInfo,
        lpProcessInformation
    );
}

static BOOL WINAPI Hook_CreateProcessA(
    LPCSTR lpApplicationName,
    LPSTR lpCommandLine,
    LPSECURITY_ATTRIBUTES lpProcessAttributes,
    LPSECURITY_ATTRIBUTES lpThreadAttributes,
    BOOL bInheritHandles,
    DWORD dwCreationFlags,
    LPVOID lpEnvironment,
    LPCSTR lpCurrentDirectory,
    LPSTARTUPINFOA lpStartupInfo,
    LPPROCESS_INFORMATION lpProcessInformation)
{
    if (ShouldPropagateA(lpApplicationName, lpCommandLine, lpCurrentDirectory)) {
        VfsLog(L"[CreateProcessA] propagating VFS hook to child");

        BOOL ok = DetourCreateProcessWithDllExA(
            lpApplicationName,
            lpCommandLine,
            lpProcessAttributes,
            lpThreadAttributes,
            bInheritHandles,
            dwCreationFlags,
            lpEnvironment,
            lpCurrentDirectory,
            lpStartupInfo,
            lpProcessInformation,
            g_selfPathA,
            g_realCreateProcessA
        );
        if (!ok) {
            VfsLog(L"[CreateProcessA] DetourCreateProcessWithDllExA failed: %lu", GetLastError());
        }
        return ok;
    }

    return g_realCreateProcessA(
        lpApplicationName,
        lpCommandLine,
        lpProcessAttributes,
        lpThreadAttributes,
        bInheritHandles,
        dwCreationFlags,
        lpEnvironment,
        lpCurrentDirectory,
        lpStartupInfo,
        lpProcessInformation
    );
}

static void InstallProcessHooks() {
    if (g_processHooksInstalled) return;
    if (!g_selfPathA[0]) {
        VfsLog(L"Cannot install process propagation hooks: self DLL path is empty");
        return;
    }

    g_realCreateProcessW = CreateProcessW;
    g_realCreateProcessA = CreateProcessA;

    DetourTransactionBegin();
    std::vector<HANDLE> threads = EnlistAllThreads();
    DetourAttach(reinterpret_cast<PVOID*>(&g_realCreateProcessW), Hook_CreateProcessW);
    DetourAttach(reinterpret_cast<PVOID*>(&g_realCreateProcessA), Hook_CreateProcessA);
    LONG err = DetourTransactionCommit();

    for (HANDLE h : threads) CloseHandle(h);

    VfsLog(L"Process DetourTransactionCommit: %ld (%s)", err, err == NO_ERROR ? L"OK" : L"FAILED");
    g_processHooksInstalled = (err == NO_ERROR);
}

static void RemoveProcessHooks() {
    if (!g_processHooksInstalled) return;

    DetourTransactionBegin();
    DetourUpdateThread(GetCurrentThread());
    DetourDetach(reinterpret_cast<PVOID*>(&g_realCreateProcessW), Hook_CreateProcessW);
    DetourDetach(reinterpret_cast<PVOID*>(&g_realCreateProcessA), Hook_CreateProcessA);
    DetourTransactionCommit();
    g_processHooksInstalled = false;
}

static void InitializeForRole() {
    wchar_t exePath[MAX_PATH] = {};
    HostRole role = DetectHostRole(exePath);
    g_hostRole = role;
    if (role == HostRole::Other) {
        return;
    }

    OpenLog(role);
    VfsLog(L"=== VFS Hook attached ===\nProcess: %s\nPID: %lu", exePath, GetCurrentProcessId());

    if (role == HostRole::SkseLoader) {
        VfsLog(L"Role: skse loader (process propagation only)");
        InstallProcessHooks();
        VfsLog(L"=== VFS Hook ready ===");
        return;
    }

    // Game and Tool both install the file hooks that serve the merged Data tree;
    // they differ only in how they were launched (and their log file).
    VfsLog(role == HostRole::Tool ? L"Role: tool (file hooks)"
                                  : L"Role: game (file hooks)");

    // Log verbosity comes from the launcher via the environment (per launch).
    wchar_t logFull[8] = {};
    GetEnvironmentVariableW(L"VFS_LOG_FULL", logFull, 8);
    g_vfsLogFull = (logFull[0] == L'1');
    VfsLog(L"Log level: %s", g_vfsLogFull ? L"full (all Data access)" : L"relevant (modded namespaces)");

    bool mapOk = g_sharedMap.Open();
    if (mapOk) {
        VfsLog(L"Shared map loaded - %s", g_sharedMap.GameDataPath().c_str());
    } else {
        VfsLog(L"Shared map not found (will operate in log-only mode)");
    }

    InstallHooks();

    // Tools additionally propagate the VFS into the x64 children they spawn (e.g.
    // DynDOLOD launching LODGenx64Win10.exe), so those children resolve modded
    // assets through the same merged Data tree. The game doesn't need this — its
    // DLL is handed over by the skse loader — so we keep its path unchanged.
    if (role == HostRole::Tool) {
        InstallProcessHooks();
    }
    VfsLog(L"=== VFS Hook ready ===");
}

BOOL APIENTRY DllMain(HMODULE hModule, DWORD reason, LPVOID) {
    switch (reason) {
    case DLL_PROCESS_ATTACH:
        if (DetourIsHelperProcess()) {
            return TRUE;
        }
        DetourRestoreAfterWith();
        g_hSelf = hModule;
        GetModuleFileNameW(hModule, g_selfPathW, MAX_PATH);
        GetModuleFileNameA(hModule, g_selfPathA, MAX_PATH);
        DisableThreadLibraryCalls(hModule);
        InitializeForRole();
        break;

    case DLL_PROCESS_DETACH:
        RemoveProcessHooks();
        RemoveHooks();
        g_sharedMap.Close();
        {
            std::lock_guard<std::mutex> lock(g_logMutex);
            if (g_log) {
                fwprintf(g_log, L"\n=== VFS Hook detached ===\n");
                fclose(g_log);
                g_log = nullptr;
            }
        }
        break;
    }
    return TRUE;
}
