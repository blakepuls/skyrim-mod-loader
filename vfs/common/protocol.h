#pragma once
#include <cstdint>

//
// Shared constants for the VFS hook DLL and provider process.
//

#define VFS_PIPE_NAME    L"\\\\.\\pipe\\SkyrimModLoaderVFS"
#define VFS_MAP_NAME     L"SkyrimModLoaderVFSMap"
#define VFS_EVENT_NAME   L"SkyrimModLoaderVFSReload"   // manual-reset event, signal to reload map
#define VFS_MAP_SIZE     (32u * 1024u * 1024u)          // 32 MB shared memory region

#define VFS_MAP_MAGIC    0x56465301u  // 'VFS\x01'
#define VFS_MAP_VERSION  2u

// ── Shared memory layout ─────────────────────────────────────────────────────
//
//  [ VfsMapHeader           ]  fixed-size header
//  [ VfsFileEntry * N       ]  file redirect entries (virtualPath -> realPath)
//  [ VfsModDirEntry * M     ]  mod root directories (for directory enumeration)
//  [ string table           ]  null-terminated UTF-16 LE strings; offsets are
//                               byte offsets from the start of the string table
//
// strTableOffset in the header is a byte offset from the START of the mapping.
//

#pragma pack(push, 4)

struct VfsMapHeader {
    uint32_t magic;              // VFS_MAP_MAGIC
    uint32_t version;            // VFS_MAP_VERSION
    uint32_t fileCount;          // number of VfsFileEntry structs
    uint32_t modDirCount;        // number of VfsModDirEntry structs
    uint32_t strTableOffset;     // byte offset from mapping start to string table
    uint32_t strTableSize;       // bytes used in the string table
    wchar_t  gameDataPath[520];  // absolute path to the game's Data directory
                                 // e.g. L"C:\\...\\Skyrim Special Edition\\Data"
    wchar_t  overwritePath[520]; // absolute path to the writable "overwrite" dir
                                 // that captures Data writes; empty = capture off
};

// Maps one virtual relative path (lowercase) -> one absolute real path.
// Both are byte offsets into the string table (-> const wchar_t*).
struct VfsFileEntry {
    uint32_t virtualPathOff;
    uint32_t realPathOff;
};

// One mod's root directory used for merged directory enumeration.
struct VfsModDirEntry {
    uint32_t priority;   // lower number = higher priority (wins conflicts)
    uint32_t pathOff;    // absolute path of the mod's root (= virtual Data dir)
};

#pragma pack(pop)
