package modinstall

import (
	"bytes"
	"strings"
	"testing"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
)

// parseFomod must tolerate the assorted text encodings FOMOD authors ship,
// because Go's encoding/xml only accepts UTF-8 and otherwise fails with a
// UTF-8/encoding error mid-install.
func TestParseFomodEncodings(t *testing.T) {
	// A minimal config whose moduleName contains a non-ASCII character (é), so a
	// botched decode would corrupt it rather than silently pass. %s is the
	// declared prolog encoding.
	tmpl := `<?xml version="1.0" encoding="%s"?>
<config>
 <moduleName>Café Mod</moduleName>
 <requiredInstallFiles><folder source="core" destination=""/></requiredInstallFiles>
</config>`
	body := func(enc string) string { return strings.Replace(tmpl, "%s", enc, 1) }

	utf16le, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewEncoder().Bytes([]byte(body("utf-16")))
	if err != nil {
		t.Fatal(err)
	}
	win1252, err := charmap.Windows1252.NewEncoder().Bytes([]byte(body("utf-8")))
	if err != nil {
		t.Fatal(err)
	}

	cases := map[string][]byte{
		"utf-8":       []byte(body("utf-8")),
		"utf-8-bom":   append([]byte{0xEF, 0xBB, 0xBF}, []byte(body("utf-8"))...),
		"utf-16-le":   utf16le,
		"windows1252": win1252,
	}

	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			cfg, err := parseFomod(bytes.NewReader(data))
			if err != nil {
				t.Fatalf("parseFomod: %v", err)
			}
			if cfg.ModuleName != "Café Mod" {
				t.Errorf("moduleName = %q, want %q", cfg.ModuleName, "Café Mod")
			}
			if len(cfg.required) != 1 {
				t.Errorf("required files = %d, want 1", len(cfg.required))
			}
		})
	}
}
