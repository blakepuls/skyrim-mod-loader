//
// NtQueryAttributesFile + NtQueryFullAttributesFile hooks
//
// These are the "stat" / existence-check equivalents.  When Skyrim checks
// whether a Data file exists before opening it, we redirect the check to the
// winning mod's file so it doesn't fall back to the missing real file.
//

#include "hooks.h"
#include "shared_map.h"
#include "log.h"
#include "../common/path_utils.h"

// relPath is filled (lowercased) whenever the path resolves under Data, even on
// a map miss, so the caller can emit diagnostic probe logging.
static bool TryRedirectAttr(const OBJECT_ATTRIBUTES* oa,
                              OBJECT_ATTRIBUTES& newObjAttr,
                              UNICODE_STRING&    newName,
                              std::wstring&      buf,
                              std::wstring&      relPath) {
    if (!oa || !oa->ObjectName) return false;
    if (!g_sharedMap.IsOpen()) return false;

    std::wstring win32Path;
    if (!ResolveDataPath(oa, win32Path, relPath)) return false;
    if (relPath.empty()) return false;

    std::wstring realPath = g_sharedMap.LookupFile(relPath);
    if (realPath.empty()) {
        // Not a mapped file. If it's a virtual directory (e.g. Data\meshes that
        // exists only because a mod provides it), redirect the existence check to
        // a real backing mod dir so the engine sees the loose dir exists and
        // enables loose-file loading.
        realPath = g_sharedMap.ResolveDir(relPath);
        if (realPath.empty()) return false;
    }

    buf = L"\\??\\" + realPath;
    newName.Buffer        = buf.data();
    newName.Length        = static_cast<USHORT>(buf.size() * sizeof(WCHAR));
    newName.MaximumLength = newName.Length;

    newObjAttr.Length                   = sizeof(OBJECT_ATTRIBUTES);
    newObjAttr.RootDirectory            = nullptr;
    newObjAttr.ObjectName               = &newName;
    newObjAttr.Attributes               = oa->Attributes;
    newObjAttr.SecurityDescriptor       = oa->SecurityDescriptor;
    newObjAttr.SecurityQualityOfService = oa->SecurityQualityOfService;
    return true;
}

NTSTATUS NTAPI Hook_NtQueryAttributesFile(POBJECT_ATTRIBUTES ObjectAttributes,
                                           PVOID              FileInformation) {
    if (tls_inHook)
        return g_realNtQueryAttributesFile(ObjectAttributes, FileInformation);
    HookGuard guard;

    OBJECT_ATTRIBUTES newObjAttr;
    UNICODE_STRING    newName;
    std::wstring      buf, relPath;

    if (TryRedirectAttr(ObjectAttributes, newObjAttr, newName, buf, relPath)) {
        VfsLog(L"[probe] qattr  hit  %s -> %s", relPath.c_str(), buf.c_str());
        return g_realNtQueryAttributesFile(&newObjAttr, FileInformation);
    }
    if (!relPath.empty() && (g_vfsLogFull || g_sharedMap.IsModdedTopDir(relPath))) {
        VfsLog(L"[probe] qattr  miss %s", relPath.c_str());
    }

    return g_realNtQueryAttributesFile(ObjectAttributes, FileInformation);
}

NTSTATUS NTAPI Hook_NtQueryFullAttributesFile(POBJECT_ATTRIBUTES ObjectAttributes,
                                               PVOID              FileInformation) {
    if (tls_inHook)
        return g_realNtQueryFullAttributesFile(ObjectAttributes, FileInformation);
    HookGuard guard;

    OBJECT_ATTRIBUTES newObjAttr;
    UNICODE_STRING    newName;
    std::wstring      buf, relPath;

    if (TryRedirectAttr(ObjectAttributes, newObjAttr, newName, buf, relPath)) {
        VfsLog(L"[probe] qfull  hit  %s -> %s", relPath.c_str(), buf.c_str());
        return g_realNtQueryFullAttributesFile(&newObjAttr, FileInformation);
    }
    if (!relPath.empty() && (g_vfsLogFull || g_sharedMap.IsModdedTopDir(relPath))) {
        VfsLog(L"[probe] qfull  miss %s", relPath.c_str());
    }

    return g_realNtQueryFullAttributesFile(ObjectAttributes, FileInformation);
}
