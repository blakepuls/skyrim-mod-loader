package vfs

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

// readUTF16Field decodes a null-terminated UTF-16 LE field.
func readUTF16Field(b []byte) string {
	u16 := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		c := binary.LittleEndian.Uint16(b[i:])
		if c == 0 {
			break
		}
		u16 = append(u16, c)
	}
	return string(utf16.Decode(u16))
}

// TestSerializeHeaderLayout locks the on-wire header layout that vfs-hook.dll
// (vfs/common/protocol.h) parses: version 2, gameDataPath at offset 24, and
// overwritePath immediately after it. A mismatch here silently breaks the hook.
func TestSerializeHeaderLayout(t *testing.T) {
	m := &Map{
		GameDataPath:  `C:\Game\Data`,
		OverwritePath: `C:\Packs\overwrite\default`,
		Files:         []FileEntry{{VirtualPath: `meshes\x.nif`, RealPath: `C:\mods\a\meshes\x.nif`}},
		ModDirs:       []ModDirEntry{{Priority: 0, Path: `C:\mods\a`}},
	}
	buf, err := serializeMap(m)
	if err != nil {
		t.Fatal(err)
	}
	if got := binary.LittleEndian.Uint32(buf[0:]); got != mapMagic {
		t.Errorf("magic = %#x, want %#x", got, mapMagic)
	}
	if got := binary.LittleEndian.Uint32(buf[4:]); got != mapVersion || mapVersion != 2 {
		t.Errorf("version = %d, want 2", got)
	}
	if headerSize != 2104 {
		t.Errorf("headerSize = %d, want 2104 (24 + 1040 + 1040)", headerSize)
	}
	if got := readUTF16Field(buf[24 : 24+pathField]); got != m.GameDataPath {
		t.Errorf("gameDataPath = %q, want %q", got, m.GameDataPath)
	}
	if got := readUTF16Field(buf[24+pathField : 24+pathField*2]); got != m.OverwritePath {
		t.Errorf("overwritePath = %q, want %q", got, m.OverwritePath)
	}
	// Entries must start right after the (now larger) header.
	if got := binary.LittleEndian.Uint32(buf[8:]); got != 1 {
		t.Errorf("fileCount = %d, want 1", got)
	}
}
