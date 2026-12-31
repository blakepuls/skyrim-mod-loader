package rootmods

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestIsRootArchive(t *testing.T) {
	cases := []struct {
		name  string
		files []string
		want  bool
	}{
		{"enb", []string{"d3d11.dll", "d3dcompiler_46e.dll", "enbseries.ini", "enbseries/effect.fx"}, true},
		{"reshade", []string{"dxgi.dll", "reshade-shaders/Shaders/x.fx", "ReShade.ini"}, true},
		{"preloader", []string{"version.dll"}, true},
		{"asi", []string{"SomeTool.asi"}, true},
		{"wrapped enb", []string{"My ENB/d3d11.dll", "My ENB/enbseries/x.fx"}, true},
		{"data mod", []string{"meshes/x.nif", "textures/y.dds"}, false},
		{"skse plugin", []string{"SKSE/Plugins/foo.dll"}, false},
		{"plugin", []string{"Foo.esp", "Foo.bsa"}, false},
	}
	for _, c := range cases {
		if got := IsRootArchive(c.files); got != c.want {
			t.Errorf("%s: IsRootArchive=%v want %v", c.name, got, c.want)
		}
	}
}

// setup builds a .root store with one ENB-like item and returns gameRoot + items.
func setup(t *testing.T) (string, []Item) {
	t.Helper()
	base := t.TempDir()
	gameRoot := filepath.Join(base, "game")
	rootStore := filepath.Join(base, "mods", ".root")

	// A vanilla file the game ships, that our ENB will shadow.
	write(t, filepath.Join(gameRoot, "d3d11.dll"), "VANILLA-D3D11")
	// The item content.
	write(t, filepath.Join(rootStore, "MyENB", "d3d11.dll"), "ENB-D3D11")
	write(t, filepath.Join(rootStore, "MyENB", "enbseries.ini"), "[GLOBAL]\nUseEffect=true")
	write(t, filepath.Join(rootStore, "MyENB", "enbseries", "effect.fx"), "shader")

	items, err := Scan(rootStore)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "MyENB" {
		t.Fatalf("scan got %+v", items)
	}
	return gameRoot, items
}

func TestReconcileDeployBackupAndRestore(t *testing.T) {
	gameRoot, items := setup(t)

	// Deploy.
	if _, err := Reconcile(gameRoot, items); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(gameRoot, "d3d11.dll")); got != "ENB-D3D11" {
		t.Fatalf("d3d11.dll = %q, want ENB copy", got)
	}
	if !exists(filepath.Join(gameRoot, "enbseries", "effect.fx")) {
		t.Error("enbseries/effect.fx not deployed")
	}
	// The shadowed vanilla file must be backed up.
	bak := filepath.Join(gameRoot, backupDir, "d3d11.dll")
	if got := read(t, bak); got != "VANILLA-D3D11" {
		t.Fatalf("backup = %q, want vanilla", got)
	}
	if !exists(manifestPath(gameRoot)) {
		t.Error("manifest not written")
	}

	// Disable everything → vanilla restored, mod files gone, manifest cleared.
	if err := RestoreVanilla(gameRoot); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(gameRoot, "d3d11.dll")); got != "VANILLA-D3D11" {
		t.Fatalf("after restore d3d11.dll = %q, want vanilla", got)
	}
	if exists(filepath.Join(gameRoot, "enbseries", "effect.fx")) {
		t.Error("enbseries/effect.fx should be removed")
	}
	if exists(filepath.Join(gameRoot, "enbseries")) {
		t.Error("emptied enbseries dir should be pruned")
	}
	if exists(manifestPath(gameRoot)) {
		t.Error("manifest should be removed when nothing is deployed")
	}
}

func TestReconcileSyncsBackInPlaceEdits(t *testing.T) {
	gameRoot, items := setup(t)
	if _, err := Reconcile(gameRoot, items); err != nil {
		t.Fatal(err)
	}

	// Simulate the in-game ENB GUI editing enbseries.ini in the game root.
	edited := "[GLOBAL]\nUseEffect=true\nBrightness=1.4"
	write(t, filepath.Join(gameRoot, "enbseries.ini"), edited)

	// Disable the item → edits must be synced back to the source before removal.
	if err := RestoreVanilla(gameRoot); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(items[0].Path, "enbseries.ini")
	if got := read(t, src); got != edited {
		t.Fatalf("source enbseries.ini = %q, want synced edit %q", got, edited)
	}
	if exists(filepath.Join(gameRoot, "enbseries.ini")) {
		t.Error("enbseries.ini should be removed from game root after disable")
	}
}

func TestReconcileClearsJournalOnSuccess(t *testing.T) {
	gameRoot, items := setup(t)
	if _, err := Reconcile(gameRoot, items); err != nil {
		t.Fatal(err)
	}
	if exists(journalPath(gameRoot)) {
		t.Error("journal should be cleared after a successful reconcile")
	}
}

// TestApplyJournalIsIdempotent simulates a crash during a deploy: a journal is left
// on disk and replayed. Applying it once must reach the target, and applying it
// again (a second crash/restart) must not corrupt the source or lose the vanilla
// backup.
func TestApplyJournalIsIdempotent(t *testing.T) {
	gameRoot, items := setup(t)
	it := items[0]

	// Build the deploy journal the way Reconcile would, with the vanilla d3d11.dll
	// present so it gets backed up.
	var j journal
	for _, f := range it.Files {
		dst := filepath.Join(gameRoot, filepath.FromSlash(f))
		backedUp := exists(dst) // only d3d11.dll pre-exists (vanilla)
		j.Deploys = append(j.Deploys, deployOp{
			Rel: f, Src: filepath.Join(it.Path, filepath.FromSlash(f)),
			Owner: it.ID, BackedUp: backedUp, PerformBackup: backedUp,
		})
		j.Result.Deployed = append(j.Result.Deployed, DeployedFile{
			Rel: f, Src: filepath.Join(it.Path, filepath.FromSlash(f)), Owner: it.ID, BackedUp: backedUp,
		})
	}
	if err := saveJournal(gameRoot, j); err != nil {
		t.Fatal(err)
	}

	// Apply twice — second call models a crash-and-restart replay after completion.
	for i := 0; i < 2; i++ {
		if err := applyJournal(gameRoot, j); err != nil {
			t.Fatalf("apply %d: %v", i, err)
		}
	}

	if got := read(t, filepath.Join(gameRoot, "d3d11.dll")); got != "ENB-D3D11" {
		t.Fatalf("d3d11.dll = %q, want ENB copy after replay", got)
	}
	if got := read(t, filepath.Join(gameRoot, backupDir, "d3d11.dll")); got != "VANILLA-D3D11" {
		t.Fatalf("vanilla backup = %q, want preserved after replay", got)
	}
	// The mod source must be untouched by replay.
	if got := read(t, filepath.Join(it.Path, "d3d11.dll")); got != "ENB-D3D11" {
		t.Fatalf("mod source d3d11.dll corrupted by replay: %q", got)
	}
	if exists(journalPath(gameRoot)) {
		t.Error("journal should be cleared after apply")
	}

	// And undeploy still restores the vanilla correctly afterwards.
	if err := RestoreVanilla(gameRoot); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(gameRoot, "d3d11.dll")); got != "VANILLA-D3D11" {
		t.Fatalf("after restore d3d11.dll = %q, want vanilla", got)
	}
}

func TestReconcileTogglePreservesUnrelatedRootFiles(t *testing.T) {
	gameRoot, items := setup(t)
	// A foreign file we never manage (e.g. SKSE) must be left untouched.
	write(t, filepath.Join(gameRoot, "skse64_loader.exe"), "SKSE")

	if _, err := Reconcile(gameRoot, items); err != nil {
		t.Fatal(err)
	}
	if err := RestoreVanilla(gameRoot); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(gameRoot, "skse64_loader.exe")); got != "SKSE" {
		t.Fatalf("foreign file disturbed: %q", got)
	}
}
