package modinstall

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func makeZip(t *testing.T, files map[string]string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "mod.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(content))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestInstallSimpleStripsWrapper(t *testing.T) {
	zipPath := makeZip(t, map[string]string{
		"SkyUI/SkyUI_SE.esp":  "esp",
		"SkyUI/SkyUI_SE.bsa":  "bsa",
		"SkyUI/readme.txt":    "hi",
	})
	mods := t.TempDir()

	insp, err := Inspect(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	if insp.Kind != KindSimple {
		t.Fatalf("kind = %q, want simple", insp.Kind)
	}

	modDir, err := InstallSimple(zipPath, mods, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"SkyUI_SE.esp", "SkyUI_SE.bsa", "readme.txt"} {
		if !exists(filepath.Join(modDir, rel)) {
			t.Errorf("missing %s", rel)
		}
	}
	if exists(filepath.Join(modDir, "SkyUI")) {
		t.Error("wrapper folder not stripped")
	}
}

func TestInstallSimpleKeepsDataRootFolder(t *testing.T) {
	// An SKSE-plugin-only archive whose single top folder is SKSE/ must NOT be
	// stripped, or the DLL lands at Plugins\… where the game never looks.
	zipPath := makeZip(t, map[string]string{
		"SKSE/Plugins/ConsoleUtilSSE.dll": "dll",
		"SKSE/Plugins/ConsoleUtilSSE.ini": "ini",
	})
	mods := t.TempDir()

	modDir, err := InstallSimple(zipPath, mods, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(modDir, "SKSE", "Plugins", "ConsoleUtilSSE.dll")) {
		t.Error("SKSE\\Plugins\\ConsoleUtilSSE.dll missing — Data root folder was wrongly stripped")
	}
	if exists(filepath.Join(modDir, "Plugins", "ConsoleUtilSSE.dll")) {
		t.Error("DLL landed at Plugins\\… — SKSE wrapper was stripped")
	}
}

func TestInstallSimpleKeepsTextureRootFolder(t *testing.T) {
	// Same hazard for a texture-only mod (single top folder textures/).
	zipPath := makeZip(t, map[string]string{
		"textures/foo/bar.dds": "dds",
		"textures/foo/baz.dds": "dds",
	})
	mods := t.TempDir()

	modDir, err := InstallSimple(zipPath, mods, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(modDir, "textures", "foo", "bar.dds")) {
		t.Error("textures\\foo\\bar.dds missing — Data root folder was wrongly stripped")
	}
}

const moduleConfig = `<?xml version="1.0" encoding="utf-8"?>
<config>
 <moduleName>Test Mod</moduleName>
 <requiredInstallFiles>
   <folder source="core" destination=""/>
 </requiredInstallFiles>
 <installSteps order="Explicit">
  <installStep name="Main">
   <optionalFileGroups order="Explicit">
    <group name="Variant" type="SelectExactlyOne">
     <plugins order="Explicit">
      <plugin name="Option A">
       <description>The A variant</description>
       <files><folder source="optA" destination=""/></files>
       <conditionFlags><flag name="variant">A</flag></conditionFlags>
       <typeDescriptor><type name="Recommended"/></typeDescriptor>
      </plugin>
      <plugin name="Option B">
       <description>The B variant</description>
       <files><folder source="optB" destination=""/></files>
       <conditionFlags><flag name="variant">B</flag></conditionFlags>
       <typeDescriptor><type name="Optional"/></typeDescriptor>
      </plugin>
     </plugins>
    </group>
   </optionalFileGroups>
  </installStep>
 </installSteps>
 <conditionalFileInstalls>
  <patterns>
   <pattern>
    <dependencies operator="And">
     <flagDependency flag="variant" value="A"/>
    </dependencies>
    <files><file source="cond/extra.txt" destination="extra.txt"/></files>
   </pattern>
  </patterns>
 </conditionalFileInstalls>
</config>`

func fomodZip(t *testing.T) string {
	return makeZip(t, map[string]string{
		"fomod/ModuleConfig.xml":  moduleConfig,
		"core/textures/core.dds":  "core",
		"optA/textures/a.dds":     "a",
		"optB/textures/b.dds":     "b",
		"cond/extra.txt":          "extra",
	})
}

func TestInspectFomod(t *testing.T) {
	insp, err := Inspect(fomodZip(t))
	if err != nil {
		t.Fatal(err)
	}
	if insp.Kind != KindFomod {
		t.Fatalf("kind = %q, want fomod", insp.Kind)
	}
	if insp.Fomod.ModuleName != "Test Mod" {
		t.Errorf("moduleName = %q", insp.Fomod.ModuleName)
	}
	if len(insp.Fomod.Steps) != 1 || len(insp.Fomod.Steps[0].Groups) != 1 {
		t.Fatalf("unexpected step/group shape: %+v", insp.Fomod.Steps)
	}
	g := insp.Fomod.Steps[0].Groups[0]
	if g.Type != "SelectExactlyOne" || len(g.Plugins) != 2 {
		t.Fatalf("group = %+v", g)
	}
	if g.Plugins[0].TypeName != "Recommended" {
		t.Errorf("Option A type = %q, want Recommended", g.Plugins[0].TypeName)
	}
}

func TestInstallFomodSelectionA(t *testing.T) {
	zipPath := fomodZip(t)
	mods := t.TempDir()

	insp, _ := Inspect(zipPath)
	optA := insp.Fomod.Steps[0].Groups[0].Plugins[0].ID // "0/0/0"

	modDir, err := InstallFomod(zipPath, mods, []string{optA}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// core (required) + optA + conditional extra.txt (flag variant=A)
	for _, rel := range []string{
		filepath.Join("textures", "core.dds"),
		filepath.Join("textures", "a.dds"),
		"extra.txt",
	} {
		if !exists(filepath.Join(modDir, rel)) {
			t.Errorf("expected %s installed", rel)
		}
	}
	// optB must NOT be installed
	if exists(filepath.Join(modDir, "textures", "b.dds")) {
		t.Error("Option B files should not be installed when A is selected")
	}
}

func TestInstallFomodSelectionB(t *testing.T) {
	zipPath := fomodZip(t)
	mods := t.TempDir()

	insp, _ := Inspect(zipPath)
	optB := insp.Fomod.Steps[0].Groups[0].Plugins[1].ID // "0/0/1"

	modDir, err := InstallFomod(zipPath, mods, []string{optB}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(modDir, "textures", "b.dds")) {
		t.Error("Option B file should be installed")
	}
	if exists(filepath.Join(modDir, "textures", "a.dds")) {
		t.Error("Option A file should not be installed")
	}
	// conditional extra.txt only triggers on variant=A
	if exists(filepath.Join(modDir, "extra.txt")) {
		t.Error("conditional extra.txt should not install for B")
	}
}
