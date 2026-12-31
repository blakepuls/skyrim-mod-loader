package main

import (
	"strings"
	"testing"
)

// indexOf returns the position of name (case-insensitive) in order, or -1.
func indexOf(order []string, name string) int {
	for i, p := range order {
		if strings.EqualFold(p, name) {
			return i
		}
	}
	return -1
}

// TestStabilizeByMasters reproduces the USSEP bug: an ESM-flagged ".esp"
// master must be ordered before the normal plugins that require it, and a
// mod-provided ".esm" master before its dependent ".esp".
func TestStabilizeByMasters(t *testing.T) {
	meta := map[string]pluginMeta{
		"skyrim.esm":   {casing: "Skyrim.esm", isMaster: true},
		"ussep.esp":    {casing: "USSEP.esp", isMaster: true, masters: []string{"skyrim.esm"}},
		"rwt - res.esm": {casing: "RWT - Res.esm", isMaster: true, masters: []string{"skyrim.esm"}},
		"lal.esp":      {casing: "LAL.esp", masters: []string{"skyrim.esm", "ussep.esp"}},
		"rwt.esp":      {casing: "RWT.esp", masters: []string{"skyrim.esm", "rwt - res.esm"}},
		"skyui.esp":    {casing: "SkyUI.esp", masters: []string{"skyrim.esm"}},
	}
	// Base order intentionally puts masters first, then normals alphabetically —
	// the same shape loadOrderLocked produces.
	base := []string{"skyrim.esm", "rwt - res.esm", "ussep.esp", "lal.esp", "rwt.esp", "skyui.esp"}

	order := stabilizeByMasters(base, meta)

	if len(order) != len(base) {
		t.Fatalf("order has %d entries, want %d: %v", len(order), len(base), order)
	}
	for _, dep := range []struct{ plugin, master string }{
		{"USSEP.esp", "Skyrim.esm"},
		{"LAL.esp", "USSEP.esp"},
		{"LAL.esp", "Skyrim.esm"},
		{"RWT.esp", "RWT - Res.esm"},
	} {
		pi, mi := indexOf(order, dep.plugin), indexOf(order, dep.master)
		if pi < 0 || mi < 0 {
			t.Fatalf("missing %s (%d) or %s (%d) in %v", dep.plugin, pi, dep.master, mi, order)
		}
		if mi >= pi {
			t.Errorf("%s (%d) must come after master %s (%d); order=%v", dep.plugin, pi, dep.master, mi, order)
		}
	}
}

// TestStabilizeByMasters_Cycle ensures a dependency cycle does not hang or drop
// entries; it falls back to base order for the unresolved remainder.
func TestStabilizeByMasters_Cycle(t *testing.T) {
	meta := map[string]pluginMeta{
		"a.esp": {casing: "A.esp", masters: []string{"b.esp"}},
		"b.esp": {casing: "B.esp", masters: []string{"a.esp"}},
	}
	order := stabilizeByMasters([]string{"a.esp", "b.esp"}, meta)
	if len(order) != 2 {
		t.Fatalf("cycle dropped entries: %v", order)
	}
}

// TestStabilizeByMasters_AbsentMasterIgnored verifies a required master that is
// not installed does not block ordering (the engine drops the plugin, but we
// must still emit a complete list).
func TestStabilizeByMasters_AbsentMasterIgnored(t *testing.T) {
	meta := map[string]pluginMeta{
		"mod.esp": {casing: "Mod.esp", masters: []string{"missing.esm"}},
	}
	order := stabilizeByMasters([]string{"mod.esp"}, meta)
	if len(order) != 1 || order[0] != "Mod.esp" {
		t.Fatalf("absent master blocked ordering: %v", order)
	}
}
