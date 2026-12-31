package skse

import (
	"fmt"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	versionDLL                  = windows.NewLazySystemDLL("version.dll")
	procGetFileVersionInfoSizeW = versionDLL.NewProc("GetFileVersionInfoSizeW")
	procGetFileVersionInfoW     = versionDLL.NewProc("GetFileVersionInfoW")
	procVerQueryValueW          = versionDLL.NewProc("VerQueryValueW")
)

// vsFixedFileInfo mirrors the Win32 VS_FIXEDFILEINFO structure (the parts we need).
type vsFixedFileInfo struct {
	Signature        uint32
	StrucVersion     uint32
	FileVersionMS    uint32
	FileVersionLS    uint32
	ProductVersionMS uint32
	ProductVersionLS uint32
	FileFlagsMask    uint32
	FileFlags        uint32
	FileOS           uint32
	FileType         uint32
	FileSubtype      uint32
	FileDateMS       uint32
	FileDateLS       uint32
}

// DetectRuntimeVersion reads the file version of SkyrimSE.exe in gamePath and
// returns it as "a.b.c.d" (e.g. "1.6.1170.0").
func DetectRuntimeVersion(gamePath string) (string, error) {
	exe := filepath.Join(gamePath, "SkyrimSE.exe")
	pPath, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return "", err
	}

	size, _, _ := procGetFileVersionInfoSizeW.Call(uintptr(unsafe.Pointer(pPath)), 0)
	if size == 0 {
		return "", fmt.Errorf("no version info for %s (is the game path correct?)", exe)
	}

	buf := make([]byte, size)
	ret, _, _ := procGetFileVersionInfoW.Call(
		uintptr(unsafe.Pointer(pPath)), 0, size, uintptr(unsafe.Pointer(&buf[0])),
	)
	if ret == 0 {
		return "", fmt.Errorf("GetFileVersionInfo failed for %s", exe)
	}

	var fixed *vsFixedFileInfo
	var fixedLen uint32
	subBlock, _ := windows.UTF16PtrFromString(`\`)
	ret, _, _ = procVerQueryValueW.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(subBlock)),
		uintptr(unsafe.Pointer(&fixed)),
		uintptr(unsafe.Pointer(&fixedLen)),
	)
	if ret == 0 || fixed == nil {
		return "", fmt.Errorf("VerQueryValue failed for %s", exe)
	}

	return fmt.Sprintf("%d.%d.%d.%d",
		fixed.FileVersionMS>>16, fixed.FileVersionMS&0xffff,
		fixed.FileVersionLS>>16, fixed.FileVersionLS&0xffff,
	), nil
}
