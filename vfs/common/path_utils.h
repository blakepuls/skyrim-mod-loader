#pragma once
#include <windows.h>
#include <winternl.h>
#include <string>

// Convert an NT object-namespace path (UNICODE_STRING) to a Win32 absolute path.
// Strips \??\ and \\.\ prefixes. Returns false for device paths (\Device\...) or
// relative paths that we can't handle.
bool NtPathToWin32(const UNICODE_STRING* us, std::wstring& out);

// Lowercase a wide string in place (returns the same string for chaining).
std::wstring& ToLowerInPlace(std::wstring& s);

// If absPath (case-insensitive) is under dataDirLower, set relPath to the
// portion after the separator and return true.
// relPath will be lowercase and use backslash separators.
// dataDirLower must already be lowercase.
bool ExtractDataRelPath(const std::wstring& absPath,
                        const std::wstring& dataDirLower,
                        std::wstring& relPath);
