package vfs

import (
	"encoding/binary"
	"fmt"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Shared memory layout (must match vfs/common/protocol.h):
//
//	[ VfsMapHeader  ]           2104 bytes (24 + 1040 gameDataPath + 1040 overwritePath)
//	[ VfsFileEntry * N ]        N * 8 bytes
//	[ VfsModDirEntry * M ]      M * 8 bytes
//	[ string table ]            variable: null-terminated UTF-16 LE strings

const (
	mapMagic   uint32 = 0x56465301
	mapVersion uint32 = 2
	mapName           = "SkyrimModLoaderVFSMap"
	MapSize    uint32 = 32 * 1024 * 1024 // 32 MB
	pathField         = 520 * 2          // bytes per wchar_t[520] path field
	headerSize        = 24 + pathField*2 // 24 scalars + gameDataPath + overwritePath
)

// SharedMemWriter creates (or re-opens) the named shared memory section and
// keeps it open so the hook DLL can access it.  Call Close when done.
type SharedMemWriter struct {
	hMap windows.Handle
	addr uintptr
	size uint32
}

func NewSharedMemWriter() *SharedMemWriter { return &SharedMemWriter{} }

func (w *SharedMemWriter) Write(m *Map) error {
	data, err := serializeMap(m)
	if err != nil {
		return err
	}
	if uint32(len(data)) > MapSize {
		return fmt.Errorf("serialized map (%d bytes) exceeds limit (%d)", len(data), MapSize)
	}

	// Create or re-use the mapping
	if w.hMap == 0 {
		name, _ := windows.UTF16PtrFromString(mapName)
		h, err := windows.CreateFileMapping(
			windows.InvalidHandle,
			nil,
			windows.PAGE_READWRITE,
			0, MapSize,
			name,
		)
		// ERROR_ALREADY_EXISTS is benign: a previous app instance or the
		// injected hook still holds the section. The handle is valid — reuse it.
		if h == 0 {
			return fmt.Errorf("CreateFileMapping: %w", err)
		}
		w.hMap = h
		w.size = MapSize

		addr, err := windows.MapViewOfFile(h, windows.FILE_MAP_WRITE, 0, 0, uintptr(MapSize))
		if err != nil {
			windows.CloseHandle(h)
			w.hMap = 0
			return fmt.Errorf("MapViewOfFile: %w", err)
		}
		w.addr = addr
	}

	// Copy data into shared memory
	dst := unsafe.Slice((*byte)(unsafe.Pointer(w.addr)), len(data))
	copy(dst, data)
	return nil
}

func (w *SharedMemWriter) Close() {
	if w.addr != 0 {
		_ = windows.UnmapViewOfFile(w.addr)
		w.addr = 0
	}
	if w.hMap != 0 {
		_ = windows.CloseHandle(w.hMap)
		w.hMap = 0
	}
}

// serializeMap encodes the Map into the binary format the hook DLL expects.
func serializeMap(m *Map) ([]byte, error) {
	// ── Build string table ────────────────────────────────────────────────────
	strTable := make([]byte, 0, 64*1024)
	offsets := make(map[string]uint32)

	addStr := func(s string) uint32 {
		if off, ok := offsets[s]; ok {
			return off
		}
		off := uint32(len(strTable))
		offsets[s] = off
		// Encode as UTF-16 LE with null terminator
		u16 := utf16.Encode([]rune(s))
		for _, c := range u16 {
			strTable = append(strTable, byte(c), byte(c>>8))
		}
		strTable = append(strTable, 0, 0) // null terminator
		return off
	}

	type fileEntryRaw struct{ virtOff, realOff uint32 }
	type modDirEntryRaw struct{ priority, pathOff uint32 }

	fileEntries := make([]fileEntryRaw, len(m.Files))
	for i, f := range m.Files {
		fileEntries[i] = fileEntryRaw{addStr(f.VirtualPath), addStr(f.RealPath)}
	}

	modDirEntries := make([]modDirEntryRaw, len(m.ModDirs))
	for i, d := range m.ModDirs {
		modDirEntries[i] = modDirEntryRaw{d.Priority, addStr(d.Path)}
	}

	// ── Compute offsets ───────────────────────────────────────────────────────
	strTableOffset := uint32(headerSize) +
		uint32(len(fileEntries))*8 +
		uint32(len(modDirEntries))*8

	// ── Assemble buffer ───────────────────────────────────────────────────────
	totalSize := strTableOffset + uint32(len(strTable))
	buf := make([]byte, totalSize)
	le := binary.LittleEndian

	// Header (24 bytes of scalars + gameDataPath[520] + overwritePath[520])
	le.PutUint32(buf[0:], mapMagic)
	le.PutUint32(buf[4:], mapVersion)
	le.PutUint32(buf[8:], uint32(len(fileEntries)))
	le.PutUint32(buf[12:], uint32(len(modDirEntries)))
	le.PutUint32(buf[16:], strTableOffset)
	le.PutUint32(buf[20:], uint32(len(strTable)))
	writeUTF16Field(buf[24:24+pathField], m.GameDataPath, 520)
	writeUTF16Field(buf[24+pathField:24+pathField*2], m.OverwritePath, 520)

	// File entries
	pos := uint32(headerSize)
	for _, fe := range fileEntries {
		le.PutUint32(buf[pos:], fe.virtOff)
		le.PutUint32(buf[pos+4:], fe.realOff)
		pos += 8
	}

	// Mod dir entries
	for _, me := range modDirEntries {
		le.PutUint32(buf[pos:], me.priority)
		le.PutUint32(buf[pos+4:], me.pathOff)
		pos += 8
	}

	// String table
	copy(buf[strTableOffset:], strTable)

	return buf, nil
}

// writeUTF16Field encodes s as UTF-16 LE into a fixed-size wchar_t[maxChars] field.
func writeUTF16Field(dst []byte, s string, maxChars int) {
	u16 := utf16.Encode([]rune(s))
	if len(u16) >= maxChars {
		u16 = u16[:maxChars-1]
	}
	for i, c := range u16 {
		off := i * 2
		dst[off] = byte(c)
		dst[off+1] = byte(c >> 8)
	}
	// null terminator
	off := len(u16) * 2
	if off+1 < len(dst) {
		dst[off] = 0
		dst[off+1] = 0
	}
}
