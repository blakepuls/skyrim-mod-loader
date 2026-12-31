package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"skyrim-mod-loader/internal/loot"
	"skyrim-mod-loader/internal/vfs"
)

// SortResult reports the outcome of an in-app LOOT sort.
type SortResult struct {
	Count    int          `json:"count"`    // plugins in the new order
	Messages []string     `json:"messages"` // libloot warnings (dirty edits, …)
	Missing  []MissingMod `json:"missing"`  // required mods/masters not installed
}

// MissingMod is a file the load order needs but doesn't have: either a master a
// plugin declares in its header, or a requirement the masterlist names. URL is a
// direct Nexus link when the masterlist provides one; otherwise the UI falls
// back to a Nexus search for Name.
type MissingMod struct {
	Name     string   `json:"name"`             // the missing file/plugin
	NeededBy []string `json:"neededBy"`         // plugins that need it
	Detail   string   `json:"detail,omitempty"` // masterlist blurb, if any
	URL      string   `json:"url,omitempty"`    // direct Nexus URL, if known
}

// SortLoadOrder sorts the active plugin set with libloot (the LOOT engine) using
// the community masterlist, and adopts the result as this pack's load order — the
// in-app equivalent of MO2's "Sort" button, with no LOOT window. The sorted order
// still passes through the master-stabilization safety net when written to the
// game, so a masterlist gap can never produce an order the engine would reject.
func (a *App) SortLoadOrder() (SortResult, error) {
	// Snapshot the current plugin set + paths under the lock, then release it for
	// the subprocess + network so the UI stays responsive.
	a.mu.Lock()
	base, meta := a.pluginOrderLocked()
	paths := a.availablePluginPathsLocked()
	gamePath := a.cfg.GamePath
	plugins := make([]loot.Plugin, 0, len(base))
	for _, key := range base {
		plugins = append(plugins, loot.Plugin{Name: meta[key].casing, Path: paths[key]})
	}
	// Masters a plugin's header requires that we don't have. These need no
	// masterlist, so they surface even for an offline / metadata-free sort.
	headerMissing := map[string][]string{} // missing (lower) -> requirers
	for _, key := range base {
		for _, req := range meta[key].masters {
			if _, present := meta[req]; !present {
				headerMissing[req] = append(headerMissing[req], meta[key].casing)
			}
		}
	}
	a.mu.Unlock()

	if len(plugins) == 0 {
		return SortResult{}, fmt.Errorf("no plugins to sort")
	}

	provider, err := vfs.NewProvider()
	if err != nil {
		return SortResult{}, err
	}
	exe := filepath.Join(provider.BinDir(), "sml-loot.exe")
	if !fileExists(exe) {
		return SortResult{}, fmt.Errorf("sml-loot.exe not found — run 'make vfs' to build it")
	}

	ctx, cancel := context.WithTimeout(a.ctx, 90*time.Second)
	defer cancel()

	// The masterlist is game-global (not per-pack), so cache it in the user cache
	// dir. A download failure falls back to any cached copy; total absence just
	// means a header-only sort instead of a full masterlist sort.
	var lists loot.Lists
	if cache, cerr := os.UserCacheDir(); cerr == nil {
		lists, _ = loot.EnsureMasterlist(ctx, filepath.Join(cache, "skyrim-mod-loader", "loot"), 24*time.Hour)
	}

	res, err := loot.Sort(ctx, exe, loot.Request{
		GamePath:   gamePath,
		LocalPath:  skyrimLocalDir(),
		Masterlist: lists.Masterlist,
		Prelude:    lists.Prelude,
		Plugins:    plugins,
	})
	if err != nil {
		return SortResult{Messages: res.Messages}, err
	}

	a.mu.Lock()
	a.profile.Plugins = res.Order
	a.saveProfileLocked()
	a.mu.Unlock()

	return SortResult{
		Count:    len(res.Order),
		Messages: res.Messages,
		Missing:  mergeMissing(headerMissing, res.Requirements),
	}, nil
}

// mergeMissing folds header-derived missing masters together with the
// masterlist's requirement entries, keyed case-insensitively by filename, so a
// missing item appears once with all of its requirers and the best available
// download hint (a masterlist URL/detail wins over a bare header reference).
func mergeMissing(headerMissing map[string][]string, reqs []loot.Requirement) []MissingMod {
	byName := map[string]*MissingMod{}
	get := func(name string) *MissingMod {
		key := strings.ToLower(name)
		m, ok := byName[key]
		if !ok {
			m = &MissingMod{Name: name}
			byName[key] = m
		}
		return m
	}

	for name, requirers := range headerMissing {
		get(name).NeededBy = append(get(name).NeededBy, requirers...)
	}
	for _, r := range reqs {
		m := get(r.Name)
		m.Name = r.Name // prefer the masterlist's casing
		if r.NeededBy != "" {
			m.NeededBy = append(m.NeededBy, r.NeededBy)
		}
		if r.Detail != "" {
			m.Detail = r.Detail
		}
		if r.URL != "" {
			m.URL = r.URL
		}
	}

	out := make([]MissingMod, 0, len(byName))
	for _, m := range byName {
		m.NeededBy = dedupeStrings(m.NeededBy)
		out = append(out, *m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if k := strings.ToLower(s); !seen[k] {
			seen[k] = true
			out = append(out, s)
		}
	}
	return out
}
