package modmeta

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	want := Meta{
		ID:             "SMIM",
		Name:           "Static Mesh Improvement Mod",
		Source:         SourceNexus,
		GameDomain:     "skyrimspecialedition",
		ModID:          659,
		FileID:         73831,
		Version:        "2.08",
		FomodSelection: []string{"opt_windows", "opt_furniture"},
		InstalledAt:    time.Now().Truncate(time.Second),
	}
	if err := s.Save(want); err != nil {
		t.Fatal(err)
	}
	got, ok := s.Load("SMIM")
	if !ok {
		t.Fatal("expected to load saved meta")
	}
	if got.ModID != want.ModID || got.FileID != want.FileID || got.Version != want.Version {
		t.Errorf("provenance not round-tripped: %+v", got)
	}
	if len(got.FomodSelection) != 2 {
		t.Errorf("fomod selection not round-tripped: %v", got.FomodSelection)
	}
}

func TestLoadMissing(t *testing.T) {
	s, _ := NewStore(t.TempDir())
	if _, ok := s.Load("nope"); ok {
		t.Error("expected miss for absent id")
	}
}

func TestUpdateAvailable(t *testing.T) {
	cases := []struct {
		name string
		m    Meta
		want bool
	}{
		{"local never updates", Meta{Source: SourceLocal, FileID: 1, LatestFileID: 2}, false},
		{"nexus same file", Meta{Source: SourceNexus, FileID: 5, LatestFileID: 5}, false},
		{"nexus no latest known", Meta{Source: SourceNexus, FileID: 5}, false},
		{"nexus newer file", Meta{Source: SourceNexus, FileID: 5, LatestFileID: 9}, true},
	}
	for _, c := range cases {
		if got := c.m.UpdateAvailable(); got != c.want {
			t.Errorf("%s: UpdateAvailable()=%v want %v", c.name, got, c.want)
		}
	}
}

func TestSaveDefaultsSource(t *testing.T) {
	s, _ := NewStore(t.TempDir())
	if err := s.Save(Meta{ID: "x"}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Load("x")
	if got.Source != SourceLocal {
		t.Errorf("expected default source local, got %q", got.Source)
	}
}

func TestAll(t *testing.T) {
	s, _ := NewStore(t.TempDir())
	_ = s.Save(Meta{ID: "a", Source: SourceLocal})
	_ = s.Save(Meta{ID: "b", Source: SourceNexus, ModID: 1})
	all := s.All()
	if len(all) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(all))
	}
	if all["b"].ModID != 1 {
		t.Errorf("entry b not loaded correctly: %+v", all["b"])
	}
}

func TestSanitizeIDPath(t *testing.T) {
	s, _ := NewStore(t.TempDir())
	if err := s.Save(Meta{ID: `weird/name:mod`}); err != nil {
		t.Fatal(err)
	}
	// File must not have escaped the store dir.
	entries, _ := os.ReadDir(s.Dir())
	if len(entries) != 1 {
		t.Fatalf("expected 1 file in store dir, got %d", len(entries))
	}
	if filepath.Ext(entries[0].Name()) != ".json" {
		t.Errorf("unexpected file %q", entries[0].Name())
	}
}

func TestHashFileMD5(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.bin")
	if err := os.WriteFile(p, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	h, sz, err := HashFileMD5(p)
	if err != nil {
		t.Fatal(err)
	}
	if sz != 5 {
		t.Errorf("size = %d want 5", sz)
	}
	// md5("hello")
	if h.Value != "5d41402abc4b2a76b9719d911017c592" {
		t.Errorf("md5 = %q", h.Value)
	}
	if h.Algo != "md5" {
		t.Errorf("algo = %q", h.Algo)
	}
}
