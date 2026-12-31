package main

import "testing"

func TestNexusDisplayName(t *testing.T) {
	cases := []struct {
		name     string
		modName  string
		fileName string
		want     string
	}{
		{"many files on one page", "Skyrim 3D Misc", "Bowls and Baskets of Food", "Skyrim 3D Misc — Bowls and Baskets of Food"},
		{"file name equals mod name", "SkyUI", "SkyUI", "SkyUI"},
		{"file name contains mod name", "SkyUI", "SkyUI SE 5.2", "SkyUI SE 5.2"},
		{"no file name", "Skyrim 3D Misc", "", "Skyrim 3D Misc"},
		{"no mod name", "", "Bowls of Food", "Bowls of Food"},
		{"whitespace trimmed", "  SkyUI  ", "  SkyUI  ", "SkyUI"},
		{"case-insensitive match keeps page title", "skyui", "SkyUI", "skyui"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := nexusDisplayName(tc.modName, tc.fileName); got != tc.want {
				t.Errorf("nexusDisplayName(%q, %q) = %q, want %q", tc.modName, tc.fileName, got, tc.want)
			}
		})
	}
}
