package main

import (
	"strings"
	"testing"

	"skyrim-mod-loader/internal/modmeta"
)

func TestBuildModMetaIni(t *testing.T) {
	ini := buildModMetaIni(modmeta.Meta{
		ID:            "SMIM",
		Source:        modmeta.SourceNexus,
		ModID:         659,
		FileID:        13017,
		Version:       "2.08",
		LatestVersion: "2.09",
		ArchiveName:   "SMIM-659-2-08.7z",
	})

	for _, want := range []string{
		"[General]",
		"gameName=SkyrimSE",
		"modid=659",
		"version=2.08",
		"newestVersion=2.09",
		"installationFile=SMIM-659-2-08.7z",
		"repository=Nexus",
		"[installedFiles]",
		"1\\modid=659",
		"1\\fileid=13017",
	} {
		if !strings.Contains(ini, want) {
			t.Errorf("meta.ini missing %q in:\n%s", want, ini)
		}
	}

	// A local mod with no Nexus link omits the Nexus-only bits.
	local := buildModMetaIni(modmeta.Meta{ID: "X", Source: modmeta.SourceLocal})
	if strings.Contains(local, "repository=Nexus") || strings.Contains(local, "[installedFiles]") {
		t.Errorf("local mod meta.ini should not claim Nexus provenance:\n%s", local)
	}
}
