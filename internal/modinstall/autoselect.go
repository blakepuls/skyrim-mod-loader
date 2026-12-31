package modinstall

import "strings"

// DefaultSelection computes a sensible auto-selection of FOMOD option IDs — the
// set a user would land on by accepting each installer's "recommended" defaults.
// It picks Required and Recommended options, plus the first usable option of any
// SelectExactlyOne / SelectAtLeastOne group that lacks an explicit recommendation
// (those group kinds must yield at least one pick). Flags set by chosen options
// are tracked as we go so conditional option types (dependencyType/patterns) and
// step <visible> expressions evaluate against a realistic running state.
//
// This is a best-effort convenience for batch installs. It's deterministic and
// safe (never selects a NotUsable option), but it is not a substitute for the
// interactive wizard when an installer's correct answer depends on the user's
// other mods — the batch UI flags multi-step FOMODs so they can be reviewed.
func DefaultSelection(cfg *FomodConfig) []string {
	if cfg == nil {
		return nil
	}
	flags := map[string]string{}
	var out []string
	for _, step := range cfg.Steps {
		if step.Visible != nil && !evalDepExpr(*step.Visible, flags) {
			continue
		}
		for _, g := range step.Groups {
			for _, id := range pickGroup(g, flags) {
				out = append(out, id)
				if p := findPlugin(g, id); p != nil {
					for _, fr := range p.SetFlags {
						flags[fr.Name] = fr.Value
					}
				}
			}
		}
	}
	return out
}

// effectiveType resolves an option's type at selection time: the first matching
// conditional TypePattern wins, else the DefaultType (when patterns exist), else
// the static TypeName, defaulting to Optional.
func effectiveType(p FomodPlugin, flags map[string]string) string {
	for _, tp := range p.TypePatterns {
		if evalDepExpr(tp.Deps, flags) {
			return tp.Type
		}
	}
	if len(p.TypePatterns) > 0 && p.DefaultType != "" {
		return p.DefaultType
	}
	if p.TypeName != "" {
		return p.TypeName
	}
	return "Optional"
}

func pickGroup(g FomodGroup, flags map[string]string) []string {
	types := make([]string, len(g.Plugins))
	for i, p := range g.Plugins {
		types[i] = effectiveType(p, flags)
	}
	preselect := func(t string) bool { return t == "Required" || t == "Recommended" }
	usable := func(t string) bool { return t != "NotUsable" }

	var picks []string
	switch g.Type {
	case "SelectAll":
		for i := range g.Plugins {
			picks = append(picks, g.Plugins[i].ID)
		}
	case "SelectExactlyOne":
		picks = append(picks, pickOne(g, types, usable))
	case "SelectAtMostOne":
		for i, t := range types {
			if preselect(t) {
				picks = append(picks, g.Plugins[i].ID)
				break
			}
		}
	case "SelectAtLeastOne":
		for i, t := range types {
			if preselect(t) && usable(t) {
				picks = append(picks, g.Plugins[i].ID)
			}
		}
		if len(picks) == 0 {
			picks = append(picks, pickOne(g, types, usable))
		}
	default: // SelectAny (and any unknown kind): honor explicit pre-selections only
		for i, t := range types {
			if preselect(t) {
				picks = append(picks, g.Plugins[i].ID)
			}
		}
	}
	// Drop any empty ids pickOne may have produced for an empty group.
	out := picks[:0]
	for _, id := range picks {
		if id != "" {
			out = append(out, id)
		}
	}
	return out
}

// pickOne chooses a single option for a must-pick group: recommended, else
// required, else first usable, else the first option.
func pickOne(g FomodGroup, types []string, usable func(string) bool) string {
	for i, t := range types {
		if t == "Recommended" {
			return g.Plugins[i].ID
		}
	}
	for i, t := range types {
		if t == "Required" {
			return g.Plugins[i].ID
		}
	}
	for i, t := range types {
		if usable(t) {
			return g.Plugins[i].ID
		}
	}
	if len(g.Plugins) > 0 {
		return g.Plugins[0].ID
	}
	return ""
}

func findPlugin(g FomodGroup, id string) *FomodPlugin {
	for i := range g.Plugins {
		if g.Plugins[i].ID == id {
			return &g.Plugins[i]
		}
	}
	return nil
}

// evalDepExpr evaluates a flag-dependency expression against the current flag
// state. An expression with no flag rules is vacuously true (always shown/typed).
func evalDepExpr(e DepExpr, flags map[string]string) bool {
	if len(e.Flags) == 0 {
		return true
	}
	if strings.EqualFold(e.Operator, "Or") {
		for _, f := range e.Flags {
			if flags[f.Name] == f.Value {
				return true
			}
		}
		return false
	}
	for _, f := range e.Flags {
		if flags[f.Name] != f.Value {
			return false
		}
	}
	return true
}
