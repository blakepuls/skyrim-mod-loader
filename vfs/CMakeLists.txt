cmake_minimum_required(VERSION 3.20)
project(skyrim-vfs LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 17)
set(CMAKE_CXX_STANDARD_REQUIRED ON)

if(NOT WIN32)
    message(FATAL_ERROR "VFS subsystem is Windows-only")
endif()

# ── Detours ──────────────────────────────────────────────────────────────────
include(FetchContent)

FetchContent_Declare(
    detours
    GIT_REPOSITORY https://github.com/microsoft/detours.git
    GIT_TAG        v4.0.1
    GIT_SHALLOW    TRUE
)
FetchContent_MakeAvailable(detours)

add_library(detours_static STATIC
    ${detours_SOURCE_DIR}/src/detours.cpp
    ${detours_SOURCE_DIR}/src/modules.cpp
    ${detours_SOURCE_DIR}/src/disasm.cpp
    ${detours_SOURCE_DIR}/src/creatwth.cpp
    ${detours_SOURCE_DIR}/src/image.cpp
)
target_include_directories(detours_static PUBLIC ${detours_SOURCE_DIR}/src)
target_compile_definitions(detours_static PRIVATE
    WIN32_LEAN_AND_MEAN
    _CRT_SECURE_NO_WARNINGS
)
target_compile_options(detours_static PRIVATE /Gy)

# ── Common definitions shared by DLL macro ───────────────────────────────────
set(VFS_COMPILE_DEFS
    WIN32_LEAN_AND_MEAN
    _CRT_SECURE_NO_WARNINGS
    UNICODE
    _UNICODE
    NOMINMAX
)

# ── vfs-hook.dll ─────────────────────────────────────────────────────────────
add_library(vfs-hook SHARED
    # Common utilities
    common/path_utils.cpp

    # Hook DLL sources
    hook/dllmain.cpp
    hook/shared_map.cpp
    hook/dir_enumerator.cpp
    hook/hook_file.cpp
    hook/hook_query.cpp
    hook/hook_dir.cpp
    hook/skse_plugin.cpp
)

target_include_directories(vfs-hook PRIVATE
    ${CMAKE_CURRENT_SOURCE_DIR}
)

target_compile_definitions(vfs-hook PRIVATE ${VFS_COMPILE_DEFS})
target_link_libraries(vfs-hook PRIVATE detours_static ntdll shlwapi)
set_target_properties(vfs-hook PROPERTIES OUTPUT_NAME "vfs-hook")

# ── vfs-provider.exe ─────────────────────────────────────────────────────────
add_executable(vfs-provider
    provider/main.cpp
)
target_compile_definitions(vfs-provider PRIVATE ${VFS_COMPILE_DEFS})
target_link_libraries(vfs-provider PRIVATE detours_static)
set_target_properties(vfs-provider PROPERTIES OUTPUT_NAME "vfs-provider")

# ── sml-loot.exe ─────────────────────────────────────────────────────────────
# Sidecar that links the vendored prebuilt libloot (built with MSVC, so its C++
# ABI matches this MSVC build) to sort a plugin set headlessly. The Go app shells
# out to it for the in-app "Sort" button. libloot.dll must sit beside the exe at
# runtime, so we copy it next to the build output.
set(LIBLOOT_DIR ${CMAKE_CURRENT_SOURCE_DIR}/third_party/libloot)
add_executable(sml-loot loot/main.cpp)
target_compile_definitions(sml-loot PRIVATE ${VFS_COMPILE_DEFS})
target_include_directories(sml-loot PRIVATE ${LIBLOOT_DIR}/include)
target_link_libraries(sml-loot PRIVATE ${LIBLOOT_DIR}/lib/libloot.lib)
set_target_properties(sml-loot PROPERTIES OUTPUT_NAME "sml-loot")
add_custom_command(TARGET sml-loot POST_BUILD
    COMMAND ${CMAKE_COMMAND} -E copy_if_different
            ${LIBLOOT_DIR}/bin/libloot.dll $<TARGET_FILE_DIR:sml-loot>
)
