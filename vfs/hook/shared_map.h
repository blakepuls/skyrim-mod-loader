#pragma once
#include <atomic>
#include <string>
#include <unordered_map>
#include <unordered_set>
#include <vector>
#include <windows.h>
#include "../common/protocol.h"

struct ModDir {
    uint32_t     priority;
    std::wstring path;  // absolute path to mod root (= the virtual Data dir)
};

class SharedMap {
public:
    SharedMap() = default;
    ~SharedMap() { Close(); }

    // Open (or re-open) the shared memory section and rebuild lookup tables.
    bool Open();
    void Close();
    bool IsOpen() const { return m_pView != nullptr; }

    // Look up a virtual relative path (lowercase, backslash-separated).
    // Returns the absolute real path, or empty string if not found.
    std::wstring LookupFile(const std::wstring& virtualRelPath) const;

    // Return absolute paths of mod subdirectories that correspond to
    // virtualSubDir (lowercase relative path, e.g. L"textures\\landscape").
    // Ordered by priority (highest priority first).
    // Only includes entries where the subdirectory actually exists on disk.
    std::vector<std::wstring> GetModDirsForSubdir(const std::wstring& virtualSubDir) const;

    // If virtualRelPath (lowercase; trailing backslash tolerated) names a
    // directory that at least one mod provides, return the highest-priority
    // real backing directory. Empty otherwise. Used to make loose dirs like
    // Data\meshes "exist" so the engine enables loose-file loading even though
    // the vanilla Data folder ships only BSAs.
    std::wstring ResolveDir(const std::wstring& virtualRelPath) const;

    // True if relPath's top-level directory (e.g. "meshes" in
    // "meshes\clutter\x.nif") is one that at least one enabled mod contributes
    // to. Used to keep the default "relevant" log digestible: a miss in a dir
    // you've modded is interesting; a miss in vanilla-only dirs is noise.
    bool IsModdedTopDir(const std::wstring& relPath) const;

    const std::wstring& GameDataPath()      const { return m_gameDataPath;      }
    const std::wstring& GameDataPathLower() const { return m_gameDataPathLower; }

    // Writable overwrite directory that captures Data writes. Empty when write
    // capture is disabled. OverwriteActive() is a fast gate for the per-open
    // read probe: false until the overwrite dir is known to hold content (either
    // at map open, or once this process captures its first write).
    const std::wstring& OverwritePath() const { return m_overwritePath; }
    bool OverwriteActive() const { return m_overwriteActive.load(std::memory_order_acquire); }
    void MarkOverwriteActive() { m_overwriteActive.store(true, std::memory_order_release); }

private:
    void BuildTables();

    HANDLE m_hMapping = nullptr;
    void*  m_pView    = nullptr;

    std::wstring m_gameDataPath;
    std::wstring m_gameDataPathLower;

    std::wstring      m_overwritePath;
    std::atomic<bool> m_overwriteActive{false};

    // virtual lowercase path -> absolute real path
    std::unordered_map<std::wstring, std::wstring> m_fileMap;

    // ordered by priority ascending (index 0 = highest priority)
    std::vector<ModDir> m_modDirs;

    // lowercase top-level dir names that mods contribute files to (e.g. "meshes")
    std::unordered_set<std::wstring> m_moddedTopDirs;
};

// Process-global shared map instance — initialised in DllMain init thread.
extern SharedMap g_sharedMap;
