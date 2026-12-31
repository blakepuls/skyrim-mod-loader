package loot

import "testing"

func TestExtractURL(t *testing.T) {
	cases := map[string]string{
		"":                            "",
		"no link here":                "",
		"get it at https://www.nexusmods.com/skyrimspecialedition/mods/12604": "https://www.nexusmods.com/skyrimspecialedition/mods/12604",
		"see [SkyUI](https://www.nexusmods.com/skyrimspecialedition/mods/12604).": "https://www.nexusmods.com/skyrimspecialedition/mods/12604",
		"trailing comma https://example.com/x,": "https://example.com/x",
	}
	for in, want := range cases {
		if got := extractURL(in); got != want {
			t.Errorf("extractURL(%q) = %q, want %q", in, got, want)
		}
	}
}

// parseStdout exercises the REQ/ORDER/MSG line parsing the same way Sort does.
func TestRequirementParsing(t *testing.T) {
	res, fatal := parseStdout("ORDER\tSkyrim.esm\nREQ\tI4IconAddon.esp\tSkyUI_SE.esp\tGet it: https://nexus/mods/1\nMSG\theads up\n")
	if fatal != "" {
		t.Fatalf("unexpected fatal: %q", fatal)
	}
	if len(res.Order) != 1 || res.Order[0] != "Skyrim.esm" {
		t.Fatalf("order = %v", res.Order)
	}
	if len(res.Requirements) != 1 {
		t.Fatalf("requirements = %v", res.Requirements)
	}
	r := res.Requirements[0]
	if r.Name != "SkyUI_SE.esp" || r.NeededBy != "I4IconAddon.esp" || r.URL != "https://nexus/mods/1" {
		t.Fatalf("requirement = %+v", r)
	}
	if len(res.Messages) != 1 {
		t.Fatalf("messages = %v", res.Messages)
	}
}
