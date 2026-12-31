//
// SKSE plugin entry points for vfs-hook.dll
//
// When the DLL lives in <Skyrim>\Data\SKSE\Plugins\, SKSE LoadLibrary's it
// during early game init. That runs our DllMain (which installs the NT hooks
// from its init thread) BEFORE the game loads its assets — no CreateRemoteThread
// injection and no timing race.
//
// Modern SKSE (2.x, post-AE) reads the exported SKSEPluginVersionData block to
// decide whether to keep the plugin loaded. Without valid version data SKSE
// FreeLibrary's us — which would tear our hooks back out — so we must provide
// it. Our hooks only touch ntdll, so the plugin is fully version-independent
// and declares no runtime/struct dependencies.
//
// We deliberately do NOT depend on the SKSE source tree: the version-data ABI
// is stable, so we declare the struct ourselves and keep the build dependency-free.
//

#include <cstdint>
#include <cstring>

extern "C" {

// Mirrors SKSE64's PluginAPI.h SKSEPluginVersionData (layout is ABI-stable).
struct SKSEPluginVersionData {
    enum { kVersion = 1 };

    // versionIndependence flags
    enum {
        kVersionIndependent_AddressLibraryPostAE = 1 << 0,
        kVersionIndependent_Signatures           = 1 << 1,
        kVersionIndependent_StructsPost629       = 1 << 2,
    };
    // versionIndependenceEx flags
    enum {
        kVersionIndependentEx_NoStructUse = 1 << 0,
    };

    uint32_t dataVersion;            // = kVersion
    uint32_t pluginVersion;          // version of THIS plugin
    char     name[256];              // null-terminated plugin name
    char     author[256];            // null-terminated author (optional)
    char     supportEmail[252];      // null-terminated email (optional)
    uint32_t versionIndependenceEx;
    uint32_t versionIndependence;
    uint32_t compatibleVersions[16]; // zero-terminated; ignored when version-independent
    uint32_t seVersionRequired;      // min SKSE version; 0 = any
};

__declspec(dllexport) SKSEPluginVersionData SKSEPlugin_Version = [] {
    SKSEPluginVersionData v{};
    v.dataVersion   = SKSEPluginVersionData::kVersion;
    v.pluginVersion = 1;
    std::strcpy(v.name, "SkyrimModLoaderVFS");
    std::strcpy(v.author, "Skyrim Mod Loader");
    // We hook ntdll only — no game offsets, structs, or signatures. Fully
    // independent of the Skyrim runtime version, so SKSE never gates us.
    v.versionIndependence   = SKSEPluginVersionData::kVersionIndependent_Signatures;
    v.versionIndependenceEx = SKSEPluginVersionData::kVersionIndependentEx_NoStructUse;
    v.seVersionRequired     = 0;
    return v;
}();

// SKSE still calls SKSEPlugin_Load on plugins it keeps. Our hooks are already
// installed from DllMain's init thread, so there is nothing to do here — but
// SKSE expects the export to exist and to succeed.
__declspec(dllexport) bool SKSEPlugin_Load(const void* /*skse*/) {
    return true;
}

} // extern "C"
