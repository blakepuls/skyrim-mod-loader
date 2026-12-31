#include "path_utils.h"
#include <algorithm>
#include <cwctype>

bool NtPathToWin32(const UNICODE_STRING* us, std::wstring& out) {
    if (!us || !us->Buffer || us->Length == 0) return false;

    std::wstring path(us->Buffer, us->Length / sizeof(wchar_t));

    if (path.compare(0, 4, L"\\??\\") == 0) {
        path.erase(0, 4);
    } else if (path.compare(0, 4, L"\\\\.\\") == 0) {
        path.erase(0, 4);
    } else if (!path.empty() && path[0] == L'\\') {
        // \Device\... or other NT namespace — not handled yet
        return false;
    }
    // else: already a bare Win32 path (shouldn't normally happen from NT APIs)

    // Normalize forward slashes
    std::replace(path.begin(), path.end(), L'/', L'\\');

    out = std::move(path);
    return true;
}

std::wstring& ToLowerInPlace(std::wstring& s) {
    std::transform(s.begin(), s.end(), s.begin(),
                   [](wchar_t c) { return static_cast<wchar_t>(towlower(c)); });
    return s;
}

bool ExtractDataRelPath(const std::wstring& absPath,
                        const std::wstring& dataDirLower,
                        std::wstring& relPath) {
    if (absPath.size() < dataDirLower.size()) return false;

    // Case-insensitive prefix compare
    for (size_t i = 0; i < dataDirLower.size(); ++i) {
        if (towlower(absPath[i]) != dataDirLower[i]) return false;
    }

    const size_t n = dataDirLower.size();

    if (absPath.size() == n) {
        relPath.clear();   // absPath IS the Data directory
        return true;
    }
    if (absPath[n] != L'\\') return false;

    relPath = absPath.substr(n + 1);
    ToLowerInPlace(relPath);
    return true;
}
