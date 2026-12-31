package modinstall

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
)

// ── Parsed FOMOD config (subset of the de-facto ModuleConfig.xml schema) ──────

// FomodConfig is the parsed installer definition presented to the UI.
type FomodConfig struct {
	ModuleName  string        `json:"moduleName"`
	ModuleImage string        `json:"moduleImage,omitempty"` // header image (resolved archive entry)
	Steps       []FomodStep   `json:"steps"`
	hasInstall  bool          // had any installable instructions at all
	required    []fileInstr   // requiredInstallFiles
	conditions  []condPattern // conditionalFileInstalls
}

type FomodStep struct {
	Name   string       `json:"name"`
	Groups []FomodGroup `json:"groups"`
	// Visible is the step's <visible> dependency expression. When non-nil the
	// step is only shown if it evaluates true against the current flag state.
	Visible *DepExpr `json:"visible,omitempty"`
}

type FomodGroup struct {
	Name    string        `json:"name"`
	Type    string        `json:"type"` // SelectExactlyOne | SelectAtMostOne | SelectAtLeastOne | SelectAny | SelectAll
	Plugins []FomodPlugin `json:"plugins"`
}

type FomodPlugin struct {
	ID          string `json:"id"` // stable id "step/group/plugin"
	Name        string `json:"name"`
	Description string `json:"description"`
	Image       string `json:"image,omitempty"` // preview image (resolved archive entry)
	TypeName    string `json:"typeName"`        // static/initial type: Required | Recommended | Optional | NotUsable | CouldBeUsable
	// Conditional typing (dependencyType): when TypePatterns is non-empty the
	// effective type is the first matching pattern's type, else DefaultType.
	DefaultType  string        `json:"defaultType,omitempty"`
	TypePatterns []TypePattern `json:"typePatterns,omitempty"`
	// SetFlags are the conditionFlags this option sets when selected; they drive
	// other options' TypePatterns and steps' Visible expressions.
	SetFlags []FlagRule `json:"setFlags,omitempty"`
	files    []fileInstr
	flags    []flagSet
}

// FlagRule is a flag name/value pair: either a flag an option sets (SetFlags) or
// a required flag value in a dependency (DepExpr.Flags).
type FlagRule struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// DepExpr is a flag-dependency expression (the subset of FOMOD <dependencies> we
// evaluate in the wizard). Operator is "And" or "Or" over Flags. Non-flag
// dependency kinds (file/game/nested) are not modeled and are treated as
// satisfied, so they never wrongly disable an option.
type DepExpr struct {
	Operator string     `json:"operator"`
	Flags    []FlagRule `json:"flags"`
}

// TypePattern is one conditional-type rule: if Deps holds, the option's type is Type.
type TypePattern struct {
	Deps DepExpr `json:"deps"`
	Type string  `json:"type"`
}

type fileInstr struct {
	source   string
	dest     string
	isFolder bool
	priority int
}

type flagSet struct {
	name  string
	value string
}

type condPattern struct {
	deps  depGroup
	files []fileInstr
}

type depGroup struct {
	operator string // "And" | "Or"
	flags    []flagDep
}

type flagDep struct {
	flag  string
	value string
}

// ── Raw XML binding ───────────────────────────────────────────────────────────

type xmlConfig struct {
	XMLName       xml.Name        `xml:"config"`
	ModuleName    string          `xml:"moduleName"`
	ModuleImage   xmlImage        `xml:"moduleImage"`
	RequiredFiles xmlFileList     `xml:"requiredInstallFiles"`
	InstallSteps  xmlInstallSteps `xml:"installSteps"`
	CondInstalls  xmlCondInstalls `xml:"conditionalFileInstalls"`
}

type xmlImage struct {
	Path string `xml:"path,attr"`
}

type xmlInstallSteps struct {
	Steps []xmlStep `xml:"installStep"`
}

type xmlStep struct {
	Name    string     `xml:"name,attr"`
	Visible xmlVisible `xml:"visible"`
	Groups  []xmlGroup `xml:"optionalFileGroups>group"`
}

// xmlVisible captures a step's <visible> condition. Authors usually wrap the
// rules in <dependencies>, but some put flagDependency directly under <visible>;
// accept both. A <visible> with no flag rules (absent, or only file/game deps we
// don't model) yields a nil DepExpr — i.e. the step is always shown.
type xmlVisible struct {
	Dependencies xmlDeps      `xml:"dependencies"`
	Flags        []xmlFlagDep `xml:"flagDependency"`
	Operator     string       `xml:"operator,attr"`
}

type xmlGroup struct {
	Name    string      `xml:"name,attr"`
	Type    string      `xml:"type,attr"`
	Plugins []xmlPlugin `xml:"plugins>plugin"`
}

type xmlPlugin struct {
	Name        string            `xml:"name,attr"`
	Description string            `xml:"description"`
	Image       xmlImage          `xml:"image"`
	Files       xmlFileList       `xml:"files"`
	Flags       []xmlFlag         `xml:"conditionFlags>flag"`
	TypeDesc    xmlTypeDescriptor `xml:"typeDescriptor"`
}

type xmlTypeDescriptor struct {
	Type struct {
		Name string `xml:"name,attr"`
	} `xml:"type"`
	DependencyType struct {
		DefaultType struct {
			Name string `xml:"name,attr"`
		} `xml:"defaultType"`
		Patterns []xmlTypePattern `xml:"patterns>pattern"`
	} `xml:"dependencyType"`
}

type xmlTypePattern struct {
	Dependencies xmlDeps `xml:"dependencies"`
	Type         struct {
		Name string `xml:"name,attr"`
	} `xml:"type"`
}

type xmlFlag struct {
	Name  string `xml:"name,attr"`
	Value string `xml:",chardata"`
}

type xmlFileList struct {
	Files   []xmlFile `xml:"file"`
	Folders []xmlFile `xml:"folder"`
}

type xmlFile struct {
	Source      string `xml:"source,attr"`
	Destination string `xml:"destination,attr"`
	Priority    int    `xml:"priority,attr"`
}

type xmlCondInstalls struct {
	Patterns []xmlPattern `xml:"patterns>pattern"`
}

type xmlPattern struct {
	Dependencies xmlDeps     `xml:"dependencies"`
	Files        xmlFileList `xml:"files"`
}

type xmlDeps struct {
	Operator string       `xml:"operator,attr"`
	Flags    []xmlFlagDep `xml:"flagDependency"`
}

type xmlFlagDep struct {
	Flag  string `xml:"flag,attr"`
	Value string `xml:"value,attr"`
}

// ── Detection & parsing ───────────────────────────────────────────────────────

// findFomodConfig returns the archive entry name of fomod/ModuleConfig.xml
// (case-insensitive, anywhere in the tree), or "" if the archive is not a FOMOD.
func findFomodConfig(names []string) string {
	for _, n := range names {
		low := strings.ToLower(n)
		if strings.HasSuffix(low, "fomod/moduleconfig.xml") || low == "fomod/moduleconfig.xml" {
			return n
		}
	}
	return ""
}

// fomodRoot returns the archive prefix that the FOMOD's source paths are
// relative to (the parent of the fomod/ folder).
func fomodRoot(configEntry string) string {
	low := strings.ToLower(norm(configEntry))
	idx := strings.Index(low, "fomod/moduleconfig.xml")
	return configEntry[:idx] // includes trailing slash, or "" at root
}

// xmlEncodingAttr matches the encoding="..." attribute inside the XML prolog so
// we can rewrite a stale declaration (e.g. "utf-16") after transcoding to UTF-8.
var xmlEncodingAttr = regexp.MustCompile(`(?i)(<\?xml[^>]*?encoding\s*=\s*")[^"]*(")`)

// normalizeXMLToUTF8 makes a ModuleConfig.xml safe for Go's UTF-8-only XML
// decoder. FOMOD authors ship these from all manner of editors, so the bytes
// may be UTF-16 (with BOM), UTF-8 with a BOM, or "UTF-8" that actually contains
// stray Windows-1252 bytes (smart quotes, accented author names). Each of those
// makes encoding/xml fail with a UTF-8/encoding error, so coerce to clean UTF-8
// first and neutralize any prolog encoding declaration that no longer matches.
func normalizeXMLToUTF8(data []byte) []byte {
	switch {
	case len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE: // UTF-16 LE BOM
		if b, err := unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM).NewDecoder().Bytes(data[2:]); err == nil {
			data = b
		}
	case len(data) >= 2 && data[0] == 0xFE && data[1] == 0xFF: // UTF-16 BE BOM
		if b, err := unicode.UTF16(unicode.BigEndian, unicode.IgnoreBOM).NewDecoder().Bytes(data[2:]); err == nil {
			data = b
		}
	case len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF: // UTF-8 BOM
		data = data[3:]
	case !utf8.Valid(data): // declared/assumed UTF-8 but isn't — treat as Windows-1252
		if b, err := charmap.Windows1252.NewDecoder().Bytes(data); err == nil {
			data = b
		}
	}
	// Content is UTF-8 now; rewrite any stale prolog declaration so the decoder
	// doesn't reject it (and so it never re-invokes a charset conversion).
	return xmlEncodingAttr.ReplaceAll(data, []byte("${1}utf-8${2}"))
}

func parseFomod(r io.Reader) (*FomodConfig, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read ModuleConfig.xml: %w", err)
	}

	var x xmlConfig
	dec := xml.NewDecoder(bytes.NewReader(normalizeXMLToUTF8(raw)))
	dec.Strict = false
	if err := dec.Decode(&x); err != nil {
		return nil, fmt.Errorf("parse ModuleConfig.xml: %w", err)
	}

	cfg := &FomodConfig{
		ModuleName:  strings.TrimSpace(x.ModuleName),
		ModuleImage: norm(strings.TrimSpace(x.ModuleImage.Path)),
	}
	cfg.required = toInstr(x.RequiredFiles)
	if len(cfg.required) > 0 {
		cfg.hasInstall = true
	}

	for si, s := range x.InstallSteps.Steps {
		step := FomodStep{Name: orDefault(s.Name, fmt.Sprintf("Step %d", si+1)), Visible: visibleExpr(s.Visible)}
		for gi, g := range s.Groups {
			group := FomodGroup{Name: g.Name, Type: orDefault(g.Type, "SelectAny")}
			for pi, p := range g.Plugins {
				plugin := FomodPlugin{
					ID:           fmt.Sprintf("%d/%d/%d", si, gi, pi),
					Name:         p.Name,
					Description:  strings.TrimSpace(p.Description),
					Image:        norm(strings.TrimSpace(p.Image.Path)),
					TypeName:     pluginType(p),
					DefaultType:  p.TypeDesc.DependencyType.DefaultType.Name,
					TypePatterns: typePatterns(p),
					files:        toInstr(p.Files),
				}
				for _, f := range p.Flags {
					v := strings.TrimSpace(f.Value)
					plugin.flags = append(plugin.flags, flagSet{name: f.Name, value: v})
					plugin.SetFlags = append(plugin.SetFlags, FlagRule{Name: f.Name, Value: v})
				}
				if len(plugin.files) > 0 {
					cfg.hasInstall = true
				}
				group.Plugins = append(group.Plugins, plugin)
			}
			step.Groups = append(step.Groups, group)
		}
		cfg.Steps = append(cfg.Steps, step)
	}

	for _, p := range x.CondInstalls.Patterns {
		cp := condPattern{deps: depGroup{operator: orDefault(strings.Title(strings.ToLower(p.Dependencies.Operator)), "And")}}
		for _, fd := range p.Dependencies.Flags {
			cp.deps.flags = append(cp.deps.flags, flagDep{flag: fd.Flag, value: fd.Value})
		}
		cp.files = toInstr(p.Files)
		if len(cp.files) > 0 {
			cfg.hasInstall = true
		}
		cfg.conditions = append(cfg.conditions, cp)
	}

	return cfg, nil
}

func toInstr(l xmlFileList) []fileInstr {
	var out []fileInstr
	for _, f := range l.Files {
		out = append(out, fileInstr{source: f.Source, dest: f.Destination, isFolder: false, priority: f.Priority})
	}
	for _, f := range l.Folders {
		out = append(out, fileInstr{source: f.Source, dest: f.Destination, isFolder: true, priority: f.Priority})
	}
	return out
}

func pluginType(p xmlPlugin) string {
	if p.TypeDesc.Type.Name != "" {
		return p.TypeDesc.Type.Name
	}
	if p.TypeDesc.DependencyType.DefaultType.Name != "" {
		return p.TypeDesc.DependencyType.DefaultType.Name
	}
	return "Optional"
}

// typePatterns extracts the conditional-type rules (dependencyType/patterns) for
// an option, in document order. Only flagDependency rules are modeled; patterns
// whose other dependency kinds we ignore evaluate on their flags alone.
func typePatterns(p xmlPlugin) []TypePattern {
	var out []TypePattern
	for _, pat := range p.TypeDesc.DependencyType.Patterns {
		out = append(out, TypePattern{Deps: depExprOf(pat.Dependencies, nil, ""), Type: pat.Type.Name})
	}
	return out
}

// visibleExpr builds a step's visibility expression, accepting flagDependency
// either nested under <dependencies> or directly under <visible>. Returns nil
// when there are no flag rules (always visible).
func visibleExpr(v xmlVisible) *DepExpr {
	expr := depExprOf(v.Dependencies, v.Flags, v.Operator)
	if len(expr.Flags) == 0 {
		return nil
	}
	return &expr
}

// depExprOf converts parsed flag dependencies into a DepExpr. extra/extraOp let
// callers fold in flagDependency elements found outside a <dependencies> wrapper.
func depExprOf(d xmlDeps, extra []xmlFlagDep, extraOp string) DepExpr {
	op := orDefault(d.Operator, orDefault(extraOp, "And"))
	expr := DepExpr{Operator: strings.Title(strings.ToLower(op))}
	for _, fd := range d.Flags {
		expr.Flags = append(expr.Flags, FlagRule{Name: fd.Flag, Value: fd.Value})
	}
	for _, fd := range extra {
		expr.Flags = append(expr.Flags, FlagRule{Name: fd.Flag, Value: fd.Value})
	}
	return expr
}

func orDefault(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// resolveImages rewrites the raw image paths parsed from ModuleConfig.xml (which
// are relative to the FOMOD package root and may differ in case/separator from
// the real archive entries) into concrete archive entry names. Paths that don't
// match anything in the archive are cleared so the UI shows no broken image.
func resolveImages(cfg *FomodConfig, root string, names []string) {
	index := make(map[string]string, len(names))
	for _, n := range names {
		nn := norm(n)
		index[strings.ToLower(nn)] = nn
	}
	resolve := func(raw string) string {
		if strings.TrimSpace(raw) == "" {
			return ""
		}
		return index[strings.ToLower(joinArchive(root, raw))]
	}
	cfg.ModuleImage = resolve(cfg.ModuleImage)
	for si := range cfg.Steps {
		for gi := range cfg.Steps[si].Groups {
			for pi := range cfg.Steps[si].Groups[gi].Plugins {
				p := &cfg.Steps[si].Groups[gi].Plugins[pi]
				p.Image = resolve(p.Image)
			}
		}
	}
}
