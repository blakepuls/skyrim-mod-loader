package main

import (
	"strings"
	"testing"
)

func TestSetIniSectionValuesAddsArchiveSettings(t *testing.T) {
	got := setIniSectionValues("[General]\nfoo=bar\n", "Archive", []iniValue{
		{Key: "bInvalidateOlderFiles", Value: "1"},
		{Key: "sResourceDataDirsFinal", Value: ""},
	})

	for _, want := range []string{
		"[Archive]",
		"bInvalidateOlderFiles=1",
		"sResourceDataDirsFinal=",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("updated ini missing %q:\n%s", want, got)
		}
	}
}

func TestSetIniSectionValuesUpdatesExistingArchiveSettings(t *testing.T) {
	got := setIniSectionValues("[Archive]\nbInvalidateOlderFiles=0\nsResourceDataDirsFinal=Data\\\n[Other]\nx=y\n", "Archive", []iniValue{
		{Key: "bInvalidateOlderFiles", Value: "1"},
		{Key: "sResourceDataDirsFinal", Value: ""},
	})

	if strings.Contains(got, "bInvalidateOlderFiles=0") {
		t.Fatalf("old bInvalidateOlderFiles value was not replaced:\n%s", got)
	}
	if strings.Contains(got, "sResourceDataDirsFinal=Data\\") {
		t.Fatalf("old sResourceDataDirsFinal value was not replaced:\n%s", got)
	}
	if count := strings.Count(got, "[Archive]"); count != 1 {
		t.Fatalf("Archive section count = %d, want 1:\n%s", count, got)
	}
	for _, want := range []string{"bInvalidateOlderFiles=1", "sResourceDataDirsFinal=", "[Other]"} {
		if !strings.Contains(got, want) {
			t.Fatalf("updated ini missing %q:\n%s", want, got)
		}
	}
}

func TestGetIniSectionValue(t *testing.T) {
	content := "[General]\nfoo=bar\n[Archive]\n; comment\nsResourceArchiveList2 = a.bsa, b.bsa\n[Other]\nx=y\n"

	if got := getIniSectionValue(content, "Archive", "sResourceArchiveList2"); got != "a.bsa, b.bsa" {
		t.Fatalf("got %q, want %q", got, "a.bsa, b.bsa")
	}
	if got := getIniSectionValue(content, "Archive", "missing"); got != "" {
		t.Fatalf("missing key got %q, want empty", got)
	}
	if got := getIniSectionValue(content, "NoSuchSection", "foo"); got != "" {
		t.Fatalf("missing section got %q, want empty", got)
	}
}

func TestMergeArchiveList(t *testing.T) {
	// Preserves existing entries and appends new ones in order.
	if got := mergeArchiveList("a.bsa, b.bsa", []string{"c.bsa"}); got != "a.bsa, b.bsa, c.bsa" {
		t.Fatalf("got %q", got)
	}
	// Case-insensitive de-dup against existing entries.
	if got := mergeArchiveList("A.bsa", []string{"a.bsa", "b.bsa"}); got != "A.bsa, b.bsa" {
		t.Fatalf("got %q", got)
	}
	// De-dup within additions.
	if got := mergeArchiveList("", []string{"x.bsa", "X.BSA", "y.bsa"}); got != "x.bsa, y.bsa" {
		t.Fatalf("got %q", got)
	}
	// Empty existing list with leading/trailing whitespace is ignored.
	if got := mergeArchiveList(" , ", []string{"only.bsa"}); got != "only.bsa" {
		t.Fatalf("got %q", got)
	}
}
