package plugins

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// buildTES4 synthesizes a minimal plugin file: a TES4 record with the given
// flags, a HEDR subrecord, and one MAST subrecord per master.
func buildTES4(flags uint32, masters []string) []byte {
	var fields bytes.Buffer
	// HEDR subrecord (12 bytes of body): version, numRecords, nextObjectID.
	writeSub(&fields, "HEDR", make([]byte, 12))
	for _, m := range masters {
		writeSub(&fields, "MAST", append([]byte(m), 0))
		writeSub(&fields, "DATA", make([]byte, 8))
	}

	var rec bytes.Buffer
	rec.WriteString("TES4")
	binary.Write(&rec, binary.LittleEndian, uint32(fields.Len())) // dataSize
	binary.Write(&rec, binary.LittleEndian, flags)
	rec.Write(make([]byte, 12)) // formID + version fields (24-byte header total)
	rec.Write(fields.Bytes())
	return rec.Bytes()
}

func writeSub(b *bytes.Buffer, typ string, body []byte) {
	b.WriteString(typ)
	binary.Write(b, binary.LittleEndian, uint16(len(body)))
	b.Write(body)
}

func writeTemp(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRead_EsmFlaggedEsp(t *testing.T) {
	// USSEP-style: .esp extension but the ESM master flag set.
	masters := []string{"Skyrim.esm", "Update.esm"}
	p := writeTemp(t, "patch.esp", buildTES4(0x1, masters))

	info, err := Read(p)
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsMaster {
		t.Errorf("ESM-flagged .esp should be a master")
	}
	if len(info.Masters) != 2 || info.Masters[0] != "skyrim.esm" || info.Masters[1] != "update.esm" {
		t.Errorf("masters = %v, want [skyrim.esm update.esm]", info.Masters)
	}
}

func TestRead_PlainEspNotMaster(t *testing.T) {
	p := writeTemp(t, "mod.esp", buildTES4(0x0, []string{"Skyrim.esm"}))
	info, err := Read(p)
	if err != nil {
		t.Fatal(err)
	}
	if info.IsMaster {
		t.Errorf("unflagged .esp should not be a master")
	}
}

func TestRead_LightFlag(t *testing.T) {
	p := writeTemp(t, "light.esp", buildTES4(0x200, nil))
	info, err := Read(p)
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsLight || !info.IsMaster {
		t.Errorf("ESL-flagged plugin should be light + master, got light=%v master=%v", info.IsLight, info.IsMaster)
	}
}

func TestRead_ExtensionImpliesMaster(t *testing.T) {
	p := writeTemp(t, "resources.esm", buildTES4(0x0, nil))
	info, err := Read(p)
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsMaster {
		t.Errorf(".esm extension should imply master even without the flag")
	}
}

func TestRead_NonPluginDegradesToExtension(t *testing.T) {
	// Garbage file with .esm extension: parse fails but extension still wins.
	p := writeTemp(t, "broken.esm", []byte("not a plugin"))
	info, _ := Read(p)
	if !info.IsMaster {
		t.Errorf("broken .esm should still be treated as a master via extension")
	}
}
