//
// vfs-provider.exe — POC injector
//
// Usage:
//   vfs-provider.exe --dll <path-to-vfs-hook.dll> [--exe <process-name>] [--pid <pid>]
//
// Default target: SkyrimSE.exe
//
// Exit codes:
//   0  success
//   1  bad arguments
//   2  target process not found
//   3  injection failed
//

#include <windows.h>
#include <tlhelp32.h>
#include <psapi.h>
#include <detours.h>

#include <cstdio>
#include <cstring>
#include <string>

// ── Process helpers ───────────────────────────────────────────────────────────

static DWORD FindProcessByName(const wchar_t* exeName) {
    HANDLE snap = CreateToolhelp32Snapshot(TH32CS_SNAPPROCESS, 0);
    if (snap == INVALID_HANDLE_VALUE) return 0;

    PROCESSENTRY32W pe = {};
    pe.dwSize = sizeof(pe);

    DWORD found = 0;
    if (Process32FirstW(snap, &pe)) {
        do {
            if (_wcsicmp(pe.szExeFile, exeName) == 0) {
                found = pe.th32ProcessID;
                break;
            }
        } while (Process32NextW(snap, &pe));
    }

    CloseHandle(snap);
    return found;
}

static std::wstring DirName(const std::wstring& path) {
    size_t slash = path.find_last_of(L"\\/");
    if (slash == std::wstring::npos) return L".";
    if (slash == 0) return path.substr(0, 1);
    return path.substr(0, slash);
}

static bool ResolveExistingFile(const std::wstring& path, wchar_t out[MAX_PATH], const wchar_t* label) {
    if (!GetFullPathNameW(path.c_str(), MAX_PATH, out, nullptr)) {
        wprintf(L"[error] Could not resolve %s path: %s\n", label, path.c_str());
        return false;
    }
    DWORD attrs = GetFileAttributesW(out);
    if (attrs == INVALID_FILE_ATTRIBUTES || (attrs & FILE_ATTRIBUTE_DIRECTORY)) {
        wprintf(L"[error] %s not found: %s\n", label, out);
        return false;
    }
    return true;
}

static std::string WideToAnsi(const std::wstring& value) {
    int bytes = WideCharToMultiByte(CP_ACP, 0, value.c_str(), -1, nullptr, 0, nullptr, nullptr);
    if (bytes <= 0) return std::string{};

    std::string out(static_cast<size_t>(bytes), '\0');
    WideCharToMultiByte(CP_ACP, 0, value.c_str(), -1, out.data(), bytes, nullptr, nullptr);
    out.pop_back();
    return out;
}

// LaunchWithDll starts exePath with vfs-hook.dll injected before entry.
// extraArgs (may be empty) is appended to the command line verbatim — the
// caller is responsible for quoting individual arguments. workDir (may be
// empty) overrides the working directory; when empty it defaults to the
// directory containing exePath, which is what most game tools expect.
static bool LaunchWithDll(const wchar_t* exePath, const wchar_t* dllPath,
                          const wchar_t* extraArgs, const wchar_t* workDir) {
    std::string dllPathA = WideToAnsi(dllPath);
    if (dllPathA.empty()) {
        wprintf(L"[error] Could not convert DLL path for Detours: %s\n", dllPath);
        return false;
    }

    std::wstring commandLine = L"\"";
    commandLine += exePath;
    commandLine += L"\"";
    if (extraArgs && extraArgs[0] != L'\0') {
        commandLine += L" ";
        commandLine += extraArgs;
    }
    std::wstring currentDir = (workDir && workDir[0] != L'\0')
                                  ? std::wstring(workDir)
                                  : DirName(exePath);

    STARTUPINFOW si = {};
    si.cb = sizeof(si);
    PROCESS_INFORMATION pi = {};

    wprintf(L"Launch : %s\n", exePath);
    wprintf(L"CmdLine: %s\n", commandLine.c_str());
    wprintf(L"WorkDir: %s\n", currentDir.c_str());
    wprintf(L"DLL    : %s\n", dllPath);

    SetLastError(0);
    BOOL ok = DetourCreateProcessWithDllExW(
        exePath,
        commandLine.data(),
        nullptr,
        nullptr,
        FALSE,
        CREATE_DEFAULT_ERROR_MODE,
        nullptr,
        currentDir.c_str(),
        &si,
        &pi,
        dllPathA.c_str(),
        nullptr
    );
    if (!ok) {
        wprintf(L"[error] DetourCreateProcessWithDllExW failed: %lu\n", GetLastError());
        return false;
    }

    wprintf(L"[ok] Launched with VFS hook (PID %lu)\n", pi.dwProcessId);
    CloseHandle(pi.hThread);
    CloseHandle(pi.hProcess);
    return true;
}

// ── Injection ─────────────────────────────────────────────────────────────────

static bool InjectDll(DWORD pid, const wchar_t* dllPath) {
    // Open with the minimum rights needed
    HANDLE hProcess = OpenProcess(
        PROCESS_CREATE_THREAD |
        PROCESS_VM_WRITE      |
        PROCESS_VM_OPERATION  |
        PROCESS_QUERY_INFORMATION,
        FALSE,
        pid
    );
    if (!hProcess) {
        wprintf(L"[error] OpenProcess(%lu) failed: %lu\n", pid, GetLastError());
        return false;
    }

    // Allocate memory in the remote process for the DLL path string
    SIZE_T pathBytes = (wcslen(dllPath) + 1) * sizeof(wchar_t);
    LPVOID remote = VirtualAllocEx(
        hProcess, nullptr, pathBytes,
        MEM_COMMIT | MEM_RESERVE, PAGE_READWRITE
    );
    if (!remote) {
        wprintf(L"[error] VirtualAllocEx failed: %lu\n", GetLastError());
        CloseHandle(hProcess);
        return false;
    }

    if (!WriteProcessMemory(hProcess, remote, dllPath, pathBytes, nullptr)) {
        wprintf(L"[error] WriteProcessMemory failed: %lu\n", GetLastError());
        VirtualFreeEx(hProcess, remote, 0, MEM_RELEASE);
        CloseHandle(hProcess);
        return false;
    }

    // CreateRemoteThread(LoadLibraryW, dllPath) — the classic injection pattern
    LPTHREAD_START_ROUTINE loadLibW = reinterpret_cast<LPTHREAD_START_ROUTINE>(
        GetProcAddress(GetModuleHandleW(L"kernel32.dll"), "LoadLibraryW")
    );

    HANDLE hThread = CreateRemoteThread(
        hProcess, nullptr, 0,
        loadLibW, remote,
        0, nullptr
    );
    if (!hThread) {
        wprintf(L"[error] CreateRemoteThread failed: %lu\n", GetLastError());
        VirtualFreeEx(hProcess, remote, 0, MEM_RELEASE);
        CloseHandle(hProcess);
        return false;
    }

    // Wait for LoadLibraryW to return (10 s timeout)
    DWORD waitResult = WaitForSingleObject(hThread, 10000);
    if (waitResult != WAIT_OBJECT_0) {
        wprintf(L"[error] Thread wait timed out or failed: %lu\n", waitResult);
        CloseHandle(hThread);
        VirtualFreeEx(hProcess, remote, 0, MEM_RELEASE);
        CloseHandle(hProcess);
        return false;
    }

    // LoadLibraryW returns the HMODULE of the loaded DLL; 0 means it failed
    DWORD exitCode = 0;
    GetExitCodeThread(hThread, &exitCode);
    bool ok = (exitCode != 0);

    if (!ok) {
        wprintf(L"[error] LoadLibraryW returned NULL — DLL load failed in target process\n");
    }

    CloseHandle(hThread);
    VirtualFreeEx(hProcess, remote, 0, MEM_RELEASE);
    CloseHandle(hProcess);
    return ok;
}

// ── main ──────────────────────────────────────────────────────────────────────

int wmain(int argc, wchar_t* argv[]) {
    std::wstring dllPath;
    std::wstring launchExe;
    std::wstring launchArgs;
    std::wstring launchWorkDir;
    std::wstring targetExe = L"SkyrimSE.exe";
    DWORD        targetPid = 0;

    for (int i = 1; i < argc; ++i) {
        if (wcscmp(argv[i], L"--dll") == 0 && i + 1 < argc) {
            dllPath = argv[++i];
        } else if (wcscmp(argv[i], L"--launch") == 0 && i + 1 < argc) {
            launchExe = argv[++i];
        } else if (wcscmp(argv[i], L"--args") == 0 && i + 1 < argc) {
            launchArgs = argv[++i];
        } else if (wcscmp(argv[i], L"--workdir") == 0 && i + 1 < argc) {
            launchWorkDir = argv[++i];
        } else if (wcscmp(argv[i], L"--exe") == 0 && i + 1 < argc) {
            targetExe = argv[++i];
        } else if (wcscmp(argv[i], L"--pid") == 0 && i + 1 < argc) {
            targetPid = static_cast<DWORD>(_wtoi(argv[++i]));
        }
    }

    if (dllPath.empty()) {
        wprintf(
            L"Usage: vfs-provider.exe --dll <path> [--exe <name>] [--pid <pid>]\n"
            L"       vfs-provider.exe --launch <exe> --dll <path> [--args <args>] [--workdir <dir>]\n"
            L"  --dll     Path to vfs-hook.dll (required)\n"
            L"  --launch  Start an executable with vfs-hook.dll loaded before entry\n"
            L"  --args    Command-line arguments to pass to --launch exe\n"
            L"  --workdir Working directory for --launch exe (default: exe's folder)\n"
            L"  --exe     Target process name  (default: SkyrimSE.exe)\n"
            L"  --pid     Target PID           (overrides --exe)\n"
        );
        return 1;
    }

    // Resolve the DLL path to an absolute path so LoadLibraryW inside the
    // target process can find it regardless of its working directory
    wchar_t absDllPath[MAX_PATH];
    if (!ResolveExistingFile(dllPath, absDllPath, L"DLL")) {
        return 1;
    }

    if (!launchExe.empty()) {
        wchar_t absLaunchExe[MAX_PATH];
        if (!ResolveExistingFile(launchExe, absLaunchExe, L"launch executable")) {
            return 1;
        }
        const wchar_t* workDirArg = launchWorkDir.empty() ? nullptr : launchWorkDir.c_str();
        if (!LaunchWithDll(absLaunchExe, absDllPath, launchArgs.c_str(), workDirArg)) {
            return 4;
        }
        return 0;
    }

    wprintf(L"DLL     : %s\n", absDllPath);

    // Locate target process
    if (targetPid == 0) {
        wprintf(L"Searching for %s ...\n", targetExe.c_str());
        targetPid = FindProcessByName(targetExe.c_str());
        if (targetPid == 0) {
            wprintf(L"[error] Process not found: %s\n", targetExe.c_str());
            return 2;
        }
    }

    wprintf(L"Target  : %s (PID %lu)\n", targetExe.c_str(), targetPid);
    wprintf(L"Injecting...\n");

    if (!InjectDll(targetPid, absDllPath)) {
        wprintf(L"[error] Injection failed\n");
        return 3;
    }

    wprintf(L"[ok] Injection successful\n");
    return 0;
}
