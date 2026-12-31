# cmake from PATH, or else the copy bundled with Visual Studio (vswhere always
# lives at this path). To use another one: make vfs CMAKE="path/to/cmake.exe"
VSWHERE := C:/Program Files (x86)/Microsoft Visual Studio/Installer/vswhere.exe
CMAKE ?= $(or $(shell command -v cmake 2>/dev/null),$(shell "$(VSWHERE)" -latest -products '*' -requires Microsoft.VisualStudio.Component.VC.CMake.Project -find '**/CMake/bin/cmake.exe' 2>/dev/null | head -n 1))
VFS_SRC   := vfs
VFS_BUILD := vfs/build

.PHONY: vfs vfs-debug clean-vfs app all

vfs:
	"$(CMAKE)" -S $(VFS_SRC) -B $(VFS_BUILD)/Release -G "Visual Studio 17 2022" -A x64
	"$(CMAKE)" --build $(VFS_BUILD)/Release --config Release

vfs-debug:
	"$(CMAKE)" -S $(VFS_SRC) -B $(VFS_BUILD)/Debug -G "Visual Studio 17 2022" -A x64
	"$(CMAKE)" --build $(VFS_BUILD)/Debug --config Debug

clean-vfs:
	rm -rf $(VFS_BUILD)

app:
	wails build
	cp $(VFS_BUILD)/Release/Release/vfs-provider.exe build/bin/
	cp $(VFS_BUILD)/Release/Release/vfs-hook.dll build/bin/
	cp $(VFS_BUILD)/Release/Release/sml-loot.exe build/bin/
	cp $(VFS_BUILD)/Release/Release/libloot.dll build/bin/

all: vfs app
