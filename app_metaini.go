package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"skyrim-mod-loader/internal/modmeta"
)

// Per-mod meta.ini emission. A real MO2 instance keeps a meta.ini in every mod
// folder recording its Nexus provenance (mod/file id, version, install archive),
// which MO2 and update-aware tools read. We hold the same data in the modmeta
// store, so we mirror it out as meta.ini to make each mod folder indistinguishable
// from one MO2 installed.

// syncModMetaInis writes/refreshes meta.ini in every scanned mod folder that has
// a provenance record. Best-effort and idempotent: a file is only rewritten when
// its contents would change, so this is cheap to call after any provenance update.
func (a *App) syncModMetaInis() {
	a.mu.Lock()
	meta := a.meta
	paths := make(map[string]string, len(a.scanned))
	for id, sm := range a.scanned {
		paths[id] = sm.Path
	}
	a.mu.Unlock()
	if meta == nil {
		return
	}
	for id, dir := range paths {
		m, ok := meta.Load(id)
		if !ok {
			continue
		}
		writeModMetaIni(filepath.Join(dir, "meta.ini"), m)
	}
}

// writeModMetaIni renders one mod's meta.ini in MO2's format, writing only when
// the content differs from what's already there.
func writeModMetaIni(path string, m modmeta.Meta) {
	content := buildModMetaIni(m)
	if existing, err := os.ReadFile(path); err == nil && string(existing) == content {
		return
	}
	_ = os.WriteFile(path, []byte(content), 0o644)
}

func buildModMetaIni(m modmeta.Meta) string {
	var b strings.Builder
	b.WriteString("[General]\n")
	b.WriteString("gameName=SkyrimSE\n")
	if m.ModID != 0 {
		fmt.Fprintf(&b, "modid=%d\n", m.ModID)
	}
	if m.Version != "" {
		fmt.Fprintf(&b, "version=%s\n", m.Version)
	}
	if m.LatestVersion != "" {
		fmt.Fprintf(&b, "newestVersion=%s\n", m.LatestVersion)
	}
	if m.Category != "" {
		fmt.Fprintf(&b, "category=%q\n", m.Category+",")
	}
	if m.ArchiveName != "" {
		fmt.Fprintf(&b, "installationFile=%s\n", m.ArchiveName)
	}
	if m.Source == modmeta.SourceNexus {
		b.WriteString("repository=Nexus\n")
	}
	if m.Endorsed {
		b.WriteString("endorsed=1\n")
	}
	// installedFiles ties the folder to a specific Nexus file, which is what MO2
	// uses to show "update available".
	if m.ModID != 0 && m.FileID != 0 {
		b.WriteString("\n[installedFiles]\n")
		fmt.Fprintf(&b, "1\\modid=%d\n", m.ModID)
		fmt.Fprintf(&b, "1\\fileid=%d\n", m.FileID)
	}
	return b.String()
}
