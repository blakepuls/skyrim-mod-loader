package main

import "testing"

func defByID(t *testing.T, id string) settingDef {
	t.Helper()
	for _, d := range settingRegistry() {
		if d.id == id {
			return d
		}
	}
	t.Fatalf("setting %q not in registry", id)
	return settingDef{}
}

func TestWindowModeRoundTrip(t *testing.T) {
	d := defByID(t, "windowMode")
	for _, mode := range []string{"fullscreen", "windowed", "borderless"} {
		f := iniFiles{}
		d.write(&f, mode)
		if got := d.read(f); got != mode {
			t.Fatalf("windowMode %q round-tripped to %q\nprefs:\n%s", mode, got, f.prefs)
		}
	}
}

func TestIntroSkipPresentEmptyVsAbsent(t *testing.T) {
	d := defByID(t, "introSkip")

	// Absent key → read returns "" so the default ("off") applies.
	if got := d.read(iniFiles{}); got != "" {
		t.Fatalf("absent introSkip read = %q, want empty", got)
	}

	// On writes an empty sIntroSequence; reading it back must report "1",
	// not be confused with the absent case.
	f := iniFiles{}
	d.write(&f, "1")
	if got := d.read(f); got != "1" {
		t.Fatalf("introSkip on read = %q, want 1\nskyrim:\n%s", got, f.skyrim)
	}

	d.write(&f, "0")
	if got := d.read(f); got != "0" {
		t.Fatalf("introSkip off read = %q, want 0\nskyrim:\n%s", got, f.skyrim)
	}
}

func TestFovWritesBothKeys(t *testing.T) {
	d := defByID(t, "fov")
	f := iniFiles{}
	d.write(&f, "90")
	if got := getIniSectionValue(f.skyrim, "Display", "fDefaultWorldFOV"); got != "90" {
		t.Fatalf("fDefaultWorldFOV = %q, want 90", got)
	}
	if got := getIniSectionValue(f.skyrim, "Display", "fDefault1stPersonFOV"); got != "90" {
		t.Fatalf("fDefault1stPersonFOV = %q, want 90", got)
	}
	if got := d.read(f); got != "90" {
		t.Fatalf("fov read = %q, want 90", got)
	}
}

func TestBoolSettingMapsRawValues(t *testing.T) {
	d := defByID(t, "vsync")
	f := iniFiles{}
	d.write(&f, "0")
	if got := getIniSectionValue(f.prefs, "Display", "iPresentInterval"); got != "0" {
		t.Fatalf("iPresentInterval = %q, want 0", got)
	}
	if got := d.read(f); got != "0" {
		t.Fatalf("vsync read = %q, want 0", got)
	}
}
