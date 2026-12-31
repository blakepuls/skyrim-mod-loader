// Package plugins parses Bethesda plugin (.esp/.esm/.esl) TES4 headers to
// determine the master flag and the plugin's required master list. This drives
// correct load order: a plugin is silently dropped by the engine if a required
// master is not active and ordered before it.
package plugins

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Plugin flag bits in the TES4 record header (offset 8).
const (
	flagMaster = 0x00000001 // ESM master flag
	flagLight  = 0x00000200 // ESL light-master flag
)

// Info describes a plugin's load-order-relevant header data.
type Info struct {
	Name     string   // on-disk casing (base name)
	IsMaster bool     // ESM/ESL flagged, or .esm/.esl extension
	IsLight  bool     // ESL light-master (0x200)
	Masters  []string // required master file names, lowercased, in header order
}

// IsPlugin reports whether name is a Bethesda plugin file.
func IsPlugin(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".esp", ".esm", ".esl":
		return true
	}
	return false
}

// hasMasterExt reports whether the extension implies master treatment.
func hasMasterExt(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".esm", ".esl":
		return true
	}
	return false
}

// Read parses the TES4 header of the plugin at path. On a parse error it still
// returns a usable Info derived from the file extension so callers degrade
// gracefully rather than dropping the plugin.
func Read(path string) (Info, error) {
	name := filepath.Base(path)
	fallback := Info{Name: name, IsMaster: hasMasterExt(name)}

	f, err := os.Open(path)
	if err != nil {
		return fallback, err
	}
	defer f.Close()

	var hdr [24]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return fallback, fmt.Errorf("read TES4 header: %w", err)
	}
	if string(hdr[0:4]) != "TES4" {
		return fallback, fmt.Errorf("not a TES4 plugin: %s", name)
	}
	dataSize := binary.LittleEndian.Uint32(hdr[4:8])
	flags := binary.LittleEndian.Uint32(hdr[8:12])

	info := Info{
		Name:     name,
		IsLight:  flags&flagLight != 0,
		IsMaster: flags&flagMaster != 0 || flags&flagLight != 0 || hasMasterExt(name),
	}

	// Cap how much field data we trust (TES4 headers are small).
	if dataSize > 1<<20 {
		dataSize = 1 << 20
	}
	fields := make([]byte, dataSize)
	if _, err := io.ReadFull(f, fields); err != nil {
		// Header flags are already set; masters may be incomplete but usable.
		return info, nil
	}
	info.Masters = parseMasters(fields)
	return info, nil
}

// parseMasters walks the TES4 field subrecords and collects MAST filenames.
func parseMasters(fields []byte) []string {
	var masters []string
	for len(fields) >= 6 {
		typ := string(fields[0:4])
		size := int(binary.LittleEndian.Uint16(fields[4:6]))
		body := fields[6:]
		if size > len(body) {
			break
		}
		if typ == "MAST" {
			name := string(bytes.TrimRight(body[:size], "\x00"))
			if name != "" {
				masters = append(masters, strings.ToLower(name))
			}
		}
		fields = body[size:]
	}
	return masters
}
