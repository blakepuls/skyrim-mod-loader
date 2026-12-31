#include "shared_map.h"
#include "../common/path_utils.h"
#include <algorithm>
#include <cwctype>

SharedMap g_sharedMap;

bool SharedMap::Open() {
    Close();

    m_hMapping = OpenFileMappingW(FILE_MAP_READ, FALSE, VFS_MAP_NAME);
    if (!m_hMapping) return false;

    m_pView = MapViewOfFile(m_hMapping, FILE_MAP_READ, 0, 0, 0);
    if (!m_pView) {
        CloseHandle(m_hMapping);
        m_hMapping = nullptr;
        return false;
    }

    auto* hdr = static_cast<const VfsMapHeader*>(m_pView);
    if (hdr->magic != VFS_MAP_MAGIC || hdr->version != VFS_MAP_VERSION) {
        Close();
        return false;
    }

    BuildTables();
    return true;
}

void SharedMap::Close() {
    m_fileMap.clear();
    m_modDirs.clear();
    m_moddedTopDirs.clear();
    m_gameDataPath.clear();
    m_gameDataPathLower.clear();
    m_overwritePath.clear();
    m_overwriteActive.store(false, std::memory_order_release);
    if (m_pView)    { UnmapViewOfFile(m_pView);  m_pView    = nullptr; }
    if (m_hMapping) { CloseHandle(m_hMapping);   m_hMapping = nullptr; }
}

// DirHasContent reports whether dir exists and holds at least one entry. Used to
// decide whether the per-open overwrite read probe is worth doing.
static bool DirHasContent(const std::wstring& dir) {
    if (dir.empty()) return false;
    std::wstring pattern = dir + L"\\*";
    WIN32_FIND_DATAW wfd = {};
    HANDLE h = FindFirstFileW(pattern.c_str(), &wfd);
    if (h == INVALID_HANDLE_VALUE) return false;
    bool any = false;
    do {
        if (wcscmp(wfd.cFileName, L".") != 0 && wcscmp(wfd.cFileName, L"..") != 0) {
            any = true;
            break;
        }
    } while (FindNextFileW(h, &wfd));
    FindClose(h);
    return any;
}

void SharedMap::BuildTables() {
    auto* hdr   = static_cast<const VfsMapHeader*>(m_pView);
    auto* bytes = static_cast<const uint8_t*>(m_pView);

    // Helper: byte offset into string table -> const wchar_t*
    auto str = [&](uint32_t off) -> const wchar_t* {
        return reinterpret_cast<const wchar_t*>(bytes + hdr->strTableOffset + off);
    };

    m_gameDataPath      = hdr->gameDataPath;
    m_gameDataPathLower = m_gameDataPath;
    ToLowerInPlace(m_gameDataPathLower);

    // Overwrite directory (write capture). Pre-existing content means the read
    // probe should run from the start; otherwise it stays off until this process
    // captures its first write (MarkOverwriteActive).
    m_overwritePath = hdr->overwritePath;
    if (!m_overwritePath.empty() && DirHasContent(m_overwritePath))
        m_overwriteActive.store(true, std::memory_order_release);

    // File entries are immediately after the header
    auto* fe = reinterpret_cast<const VfsFileEntry*>(hdr + 1);
    m_fileMap.reserve(hdr->fileCount);
    for (uint32_t i = 0; i < hdr->fileCount; ++i) {
        const wchar_t* virt = str(fe[i].virtualPathOff);
        m_fileMap.emplace(virt, str(fe[i].realPathOff));
        // Record the top-level dir (text up to the first backslash) so we can
        // tell which namespaces are actually modded.
        const wchar_t* slash = wcschr(virt, L'\\');
        if (slash) m_moddedTopDirs.emplace(virt, slash);
    }

    // Mod dir entries follow file entries
    auto* me = reinterpret_cast<const VfsModDirEntry*>(fe + hdr->fileCount);
    m_modDirs.reserve(hdr->modDirCount);
    for (uint32_t i = 0; i < hdr->modDirCount; ++i) {
        m_modDirs.push_back({ me[i].priority, str(me[i].pathOff) });
    }

    std::sort(m_modDirs.begin(), m_modDirs.end(),
              [](const ModDir& a, const ModDir& b) { return a.priority < b.priority; });
}

std::wstring SharedMap::LookupFile(const std::wstring& virtualRelPath) const {
    auto it = m_fileMap.find(virtualRelPath);
    return it != m_fileMap.end() ? it->second : std::wstring{};
}

std::wstring SharedMap::ResolveDir(const std::wstring& virtualRelPath) const {
    std::wstring rel = virtualRelPath;
    while (!rel.empty() && (rel.back() == L'\\' || rel.back() == L'/')) rel.pop_back();
    if (rel.empty()) return std::wstring{};
    auto dirs = GetModDirsForSubdir(rel);
    return dirs.empty() ? std::wstring{} : dirs.front();
}

bool SharedMap::IsModdedTopDir(const std::wstring& relPath) const {
    size_t slash = relPath.find(L'\\');
    std::wstring top = (slash == std::wstring::npos) ? relPath : relPath.substr(0, slash);
    return m_moddedTopDirs.find(top) != m_moddedTopDirs.end();
}

std::vector<std::wstring> SharedMap::GetModDirsForSubdir(const std::wstring& virtualSubDir) const {
    std::vector<std::wstring> result;
    for (auto& md : m_modDirs) {
        std::wstring candidate = virtualSubDir.empty()
            ? md.path
            : md.path + L"\\" + virtualSubDir;
        // NOTE: called from inside a hook where s_inHook is true,
        // so GetFileAttributesW re-enters our NtQueryAttributesFile hook
        // which checks s_inHook and passes straight through.
        DWORD attrs = GetFileAttributesW(candidate.c_str());
        if (attrs != INVALID_FILE_ATTRIBUTES && (attrs & FILE_ATTRIBUTE_DIRECTORY)) {
            result.push_back(std::move(candidate));
        }
    }
    return result;
}
