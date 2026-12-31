package modinstall

import (
	"strings"
	"testing"
)

// A FOMOD that gates options on condition flags, mirroring "update" installers
// like Veydosebrom: an early step sets a flag, and a later step's options use
// dependencyType patterns (defaulting to NotUsable) plus a <visible> condition.
const condModuleConfig = `<?xml version="1.0" encoding="utf-8"?>
<config>
 <moduleName>Cond Mod</moduleName>
 <installSteps order="Explicit">
  <installStep name="ENB?">
   <optionalFileGroups>
    <group name="Do you use an ENB?" type="SelectExactlyOne">
     <plugins>
      <plugin name="Yes">
       <files/>
       <conditionFlags><flag name="enb">on</flag></conditionFlags>
       <typeDescriptor><type name="Optional"/></typeDescriptor>
      </plugin>
      <plugin name="No">
       <files/>
       <conditionFlags><flag name="enb">off</flag></conditionFlags>
       <typeDescriptor><type name="Optional"/></typeDescriptor>
      </plugin>
     </plugins>
    </group>
   </optionalFileGroups>
  </installStep>
  <installStep name="ENB Patch">
   <visible>
    <dependencies operator="And">
     <flagDependency flag="enb" value="on"/>
    </dependencies>
   </visible>
   <optionalFileGroups>
    <group name="ENB Support" type="SelectExactlyOne">
     <plugins>
      <plugin name="Install ENB patch">
       <files/>
       <typeDescriptor>
        <dependencyType>
         <defaultType name="NotUsable"/>
         <patterns>
          <pattern>
           <dependencies operator="And">
            <flagDependency flag="enb" value="on"/>
           </dependencies>
           <type name="Recommended"/>
          </pattern>
         </patterns>
        </dependencyType>
       </typeDescriptor>
      </plugin>
     </plugins>
    </group>
   </optionalFileGroups>
  </installStep>
 </installSteps>
</config>`

func TestParseFomodConditionalTypes(t *testing.T) {
	cfg, err := parseFomod(strings.NewReader(condModuleConfig))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Steps) != 2 {
		t.Fatalf("steps = %d, want 2", len(cfg.Steps))
	}

	// Step 1 options set condition flags, surfaced for the wizard's flag tracking.
	yes := cfg.Steps[0].Groups[0].Plugins[0]
	if len(yes.SetFlags) != 1 || yes.SetFlags[0].Name != "enb" || yes.SetFlags[0].Value != "on" {
		t.Errorf("Yes.SetFlags = %+v, want enb=on", yes.SetFlags)
	}

	// Step 2 is hidden unless enb=on.
	vis := cfg.Steps[1].Visible
	if vis == nil {
		t.Fatal("step 2 Visible = nil, want a flag condition")
	}
	if vis.Operator != "And" || len(vis.Flags) != 1 || vis.Flags[0].Name != "enb" || vis.Flags[0].Value != "on" {
		t.Errorf("step 2 Visible = %+v, want And enb=on", vis)
	}

	// Step 2's option defaults to NotUsable but flips to Recommended when enb=on.
	patch := cfg.Steps[1].Groups[0].Plugins[0]
	if patch.TypeName != "NotUsable" {
		t.Errorf("patch.TypeName = %q, want NotUsable (the default)", patch.TypeName)
	}
	if patch.DefaultType != "NotUsable" {
		t.Errorf("patch.DefaultType = %q, want NotUsable", patch.DefaultType)
	}
	if len(patch.TypePatterns) != 1 {
		t.Fatalf("patch.TypePatterns = %+v, want 1", patch.TypePatterns)
	}
	tp := patch.TypePatterns[0]
	if tp.Type != "Recommended" {
		t.Errorf("pattern type = %q, want Recommended", tp.Type)
	}
	if tp.Deps.Operator != "And" || len(tp.Deps.Flags) != 1 || tp.Deps.Flags[0].Name != "enb" || tp.Deps.Flags[0].Value != "on" {
		t.Errorf("pattern deps = %+v, want And enb=on", tp.Deps)
	}
}

// A dependencyType whose pattern keys on a non-flag dependency (file/game), with
// no flagDependency. This shape produced a nil Deps.Flags slice that marshals to
// JSON `null`, which blanked the wizard until depSatisfied learned to tolerate
// it. Lock in that the parser emits an empty (non-flag) dependency here.
const nonFlagDepTypeConfig = `<?xml version="1.0" encoding="utf-8"?>
<config>
 <moduleName>NonFlag Mod</moduleName>
 <installSteps order="Explicit">
  <installStep name="Patch">
   <optionalFileGroups>
    <group name="SkyUI patch" type="SelectAny">
     <plugins>
      <plugin name="Install if SkyUI present">
       <files/>
       <typeDescriptor>
        <dependencyType>
         <defaultType name="Optional"/>
         <patterns>
          <pattern>
           <dependencies operator="And">
            <fileDependency file="SkyUI_SE.esp" state="Active"/>
           </dependencies>
           <type name="Recommended"/>
          </pattern>
         </patterns>
        </dependencyType>
       </typeDescriptor>
      </plugin>
     </plugins>
    </group>
   </optionalFileGroups>
  </installStep>
 </installSteps>
</config>`

func TestParseFomodNonFlagDependencyType(t *testing.T) {
	cfg, err := parseFomod(strings.NewReader(nonFlagDepTypeConfig))
	if err != nil {
		t.Fatal(err)
	}
	p := cfg.Steps[0].Groups[0].Plugins[0]
	if len(p.TypePatterns) != 1 {
		t.Fatalf("TypePatterns = %+v, want 1", p.TypePatterns)
	}
	// The pattern has no flagDependency, so its modeled flags are empty. The
	// wizard treats this as "satisfied" (unmodeled deps don't disable options);
	// it must not crash on the resulting JSON `flags: null`.
	if got := len(p.TypePatterns[0].Deps.Flags); got != 0 {
		t.Errorf("Deps.Flags = %d, want 0 (no modeled flag deps)", got)
	}
}
