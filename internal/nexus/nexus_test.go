package nexus

import "testing"

func TestParseNXM(t *testing.T) {
	link, err := ParseNXM("nxm://skyrimspecialedition/mods/659/files/73831?key=abc123&expires=1700000000&user_id=42")
	if err != nil {
		t.Fatal(err)
	}
	if link.Domain != "skyrimspecialedition" {
		t.Errorf("domain = %q", link.Domain)
	}
	if link.ModID != 659 || link.FileID != 73831 {
		t.Errorf("ids = %d/%d", link.ModID, link.FileID)
	}
	if link.Key != "abc123" || link.Expires != "1700000000" {
		t.Errorf("key/expires = %q/%q", link.Key, link.Expires)
	}
	if link.UserID != "42" {
		t.Errorf("user_id = %q", link.UserID)
	}
}

func TestParseNXMRejectsNonNxm(t *testing.T) {
	if _, err := ParseNXM("https://example.com/mods/1/files/2"); err == nil {
		t.Error("expected error for non-nxm scheme")
	}
	if _, err := ParseNXM("nxm://skyrimspecialedition/mods/659"); err == nil {
		t.Error("expected error for short path")
	}
}

func TestLatestFileFollowsChain(t *testing.T) {
	r := FilesResult{
		Files: []FileInfo{
			{FileID: 1, Version: "1.0"},
			{FileID: 2, Version: "1.1"},
			{FileID: 3, Version: "1.2"},
		},
		FileUpdates: []FileUpdate{
			{OldFileID: 1, NewFileID: 2},
			{OldFileID: 2, NewFileID: 3},
		},
	}
	f, ok := r.LatestFile(1)
	if !ok {
		t.Fatal("expected an update from file 1")
	}
	if f.FileID != 3 || f.Version != "1.2" {
		t.Errorf("latest = %+v, want file 3 v1.2", f)
	}
}

func TestLatestFileNoUpdate(t *testing.T) {
	r := FilesResult{
		Files:       []FileInfo{{FileID: 3, Version: "1.2"}},
		FileUpdates: []FileUpdate{{OldFileID: 1, NewFileID: 2}, {OldFileID: 2, NewFileID: 3}},
	}
	if _, ok := r.LatestFile(3); ok {
		t.Error("file 3 is the head of the chain; expected no update")
	}
}

func TestLatestFileBreaksCycle(t *testing.T) {
	r := FilesResult{
		Files:       []FileInfo{{FileID: 1}, {FileID: 2}},
		FileUpdates: []FileUpdate{{OldFileID: 1, NewFileID: 2}, {OldFileID: 2, NewFileID: 1}},
	}
	// Must terminate, not loop forever.
	f, ok := r.LatestFile(1)
	if !ok || f.FileID != 2 {
		t.Errorf("expected to advance to 2 then stop, got %+v ok=%v", f, ok)
	}
}
