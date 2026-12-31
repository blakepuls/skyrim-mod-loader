package rootmods

import (
	"path/filepath"
	"testing"
)

// A NAT-style "main files" wrapper: Data/ (EVLaS.cfg) + enbseries/ (with W/) +
// enblocal.ini. The Data/ part must split off; enbseries/ must stay nested.
func TestNormalizeDropSplitsDataKeepsEnbseries(t *testing.T) {
	root := t.TempDir()
	item := filepath.Join(root, "0- INSTALL MAIN FILES FIRST")
	write(t, filepath.Join(item, "Data", "SKSE", "Plugins", "EVLaS.cfg"), "cfg")
	write(t, filepath.Join(item, "enbseries", "W", "Sunny.ini"), "weather")
	write(t, filepath.Join(item, "enbseries", "enbeffect.fx"), "shader")
	write(t, filepath.Join(item, "enblocal.ini"), "local")

	dataDir, wholeIsData, err := NormalizeDrop(item)
	if err != nil {
		t.Fatal(err)
	}
	if wholeIsData {
		t.Fatal("wrapper wrongly flagged as whole-Data")
	}
	if dataDir == "" {
		t.Fatal("Data/ subfolder was not split out")
	}
	// The Data content moved out, with its structure intact.
	if !exists(filepath.Join(dataDir, "SKSE", "Plugins", "EVLaS.cfg")) {
		t.Error("split Data dir missing EVLaS.cfg at SKSE/Plugins")
	}
	// Data/ is gone from the root item; enbseries/ + enblocal.ini remain.
	if exists(filepath.Join(item, "Data")) {
		t.Error("Data/ should have been removed from the root item")
	}
	if !exists(filepath.Join(item, "enbseries", "W", "Sunny.ini")) {
		t.Error("enbseries/W/Sunny.ini should remain (deploys to GameRoot/enbseries/W/)")
	}
	if !exists(filepath.Join(item, "enblocal.ini")) {
		t.Error("enblocal.ini should remain at the root item top level")
	}
}

// Dragging the enbseries folder on its own: it must be re-nested under
// enbseries/ so it deploys to <GameRoot>/enbseries/ instead of being flattened.
func TestNormalizeDropNestsBareStructuralFolder(t *testing.T) {
	root := t.TempDir()
	item := filepath.Join(root, "enbseries")
	write(t, filepath.Join(item, "W", "Cloudy.ini"), "weather")
	write(t, filepath.Join(item, "enbeffect.fx"), "shader")

	dataDir, wholeIsData, err := NormalizeDrop(item)
	if err != nil {
		t.Fatal(err)
	}
	if dataDir != "" || wholeIsData {
		t.Fatalf("unexpected data split: dataDir=%q wholeIsData=%v", dataDir, wholeIsData)
	}
	// Contents now live under enbseries/ → deploys to <GameRoot>/enbseries/W/...
	if !exists(filepath.Join(item, "enbseries", "W", "Cloudy.ini")) {
		t.Error("weather file not re-nested under enbseries/")
	}
	if exists(filepath.Join(item, "W")) {
		t.Error("W/ should have moved under enbseries/, not stayed at top level")
	}
}

// Dragging a bare Data folder: the whole thing is Data content.
func TestNormalizeDropWholeData(t *testing.T) {
	root := t.TempDir()
	item := filepath.Join(root, "Data")
	write(t, filepath.Join(item, "SKSE", "Plugins", "x.cfg"), "cfg")

	_, wholeIsData, err := NormalizeDrop(item)
	if err != nil {
		t.Fatal(err)
	}
	if !wholeIsData {
		t.Error("a dropped Data folder should be flagged wholeIsData")
	}
}
