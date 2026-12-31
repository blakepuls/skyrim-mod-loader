#pragma once
#include <windows.h>

// Callable from any translation unit in vfs-hook.dll.
// Thread-safe. No-ops if the log file isn't open yet.
void VfsLog(const wchar_t* fmt, ...);

// Log verbosity, set once at init from the VFS_LOG_FULL env var.
//   false (default): "relevant" — redirects + misses only in modded namespaces.
//   true  ("full"):  every Data-relative access the game makes.
extern bool g_vfsLogFull;
