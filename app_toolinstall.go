package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"skyrim-mod-loader/internal/nexus"
	"skyrim-mod-loader/internal/store"
	"skyrim-mod-loader/internal/toolinstall"
)

// InstallableTool is the frontend view of a catalog tool the loader can
// download + install one-click, mirroring SkseSetup / EnbSeriesSetup.
type InstallableTool struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Source    string `json:"source"`            // "github" | "nexus"
	Installed bool   `json:"installed"`         // a registered tool of this kind has a present exe
	ToolID    string `json:"toolId,omitempty"`  // registered tool id, when installed
	Exe       string `json:"exe,omitempty"`     // installed exe path, when installed
	UseVfs    bool   `json:"useVfs"`            // launches inside the VFS
	NexusPage string `json:"nexusPage,omitempty"` // mod page, for the manual fallback
}

// GetInstallableTools returns the auto-install catalog with per-tool status.
func (a *App) GetInstallableTools() []InstallableTool {
	a.mu.Lock()
	byKind := map[string]store.Tool{}
	for _, t := range a.cfg.Tools {
		if t.Kind != "" {
			byKind[t.Kind] = t
		}
	}
	a.mu.Unlock()

	out := make([]InstallableTool, 0, len(toolinstall.Tools))
	for _, c := range toolinstall.Tools {
		it := InstallableTool{
			Kind:      c.Kind,
			Name:      c.Name,
			Source:    string(c.Source),
			UseVfs:    c.UseVfs,
			NexusPage: c.PageURL,
		}
		if reg, ok := byKind[c.Kind]; ok && fileExists(reg.Exe) {
			it.Installed = true
			it.ToolID = reg.ID
			it.Exe = reg.Exe
		}
		out = append(out, it)
	}
	return out
}

// InstallTool downloads and installs a catalog tool into the managed tools
// store, then registers it so it appears in the launcher. GitHub-hosted tools
// always install; Nexus-hosted tools install directly only when the account is
// Premium (the API returns a download link). Otherwise it returns an error
// flagged for the frontend to offer the "Open on Nexus" fallback.
func (a *App) InstallTool(kind string) error {
	c, ok := toolinstall.ByKind(kind)
	if !ok {
		return fmt.Errorf("unknown tool %q", kind)
	}

	destDir, err := a.toolStoreDir(kind)
	if err != nil {
		return a.setVfsError(err)
	}

	switch c.Source {
	case toolinstall.SourceGitHub:
		url, _, rerr := toolinstall.ResolveGitHub(c.Repo, c.AssetHint)
		if rerr != nil {
			return a.setVfsError(fmt.Errorf("find %s download: %w", c.Name, rerr))
		}
		if err := toolinstall.DownloadExtract(url, destDir); err != nil {
			return a.setVfsError(fmt.Errorf("install %s: %w", c.Name, err))
		}
	case toolinstall.SourceNexus:
		if err := a.installNexusTool(c, destDir); err != nil {
			return a.setVfsError(err)
		}
	default:
		return a.setVfsError(fmt.Errorf("unsupported source for %s", c.Name))
	}

	exe, err := toolinstall.FindExe(destDir, c.ExeNames)
	if err != nil {
		return a.setVfsError(fmt.Errorf("%s installed but its executable wasn't found: %w", c.Name, err))
	}

	if _, err := a.registerCatalogTool(c, exe); err != nil {
		return a.setVfsError(err)
	}
	a.vfsMu.Lock()
	a.vfsError = ""
	a.vfsMu.Unlock()
	return nil
}

// nexusFallbackPrefix marks an InstallTool error as "couldn't auto-download from
// Nexus" so the frontend knows to show the Open-on-Nexus button.
const nexusFallbackPrefix = "nexus-fallback: "

// installNexusTool resolves the mod's main file to a direct download link and
// installs it. A non-Premium account (or a missing key) can't get a link, so we
// return a nexus-fallback error the UI turns into an "Open on Nexus" action.
func (a *App) installNexusTool(c toolinstall.Catalog, destDir string) error {
	client := a.nexusClient()
	if !client.HasKey() {
		return fmt.Errorf("%sno Nexus API key set — download %s from its mod page, then drag the archive in", nexusFallbackPrefix, c.Name)
	}

	ctx := context.Background()
	files, err := client.Files(ctx, c.Domain, c.ModID)
	if err != nil {
		return fmt.Errorf("%slook up %s on Nexus failed: %v", nexusFallbackPrefix, c.Name, err)
	}
	file, ok := pickMainFile(files)
	if !ok {
		return fmt.Errorf("%sno main download file found for %s on Nexus", nexusFallbackPrefix, c.Name)
	}

	// Premium accounts get CDN links with an empty key; free accounts get an
	// error here, which we route to the fallback.
	links, err := client.DownloadLink(ctx, c.Domain, c.ModID, file.FileID, "", "")
	if err != nil || len(links) == 0 {
		return fmt.Errorf("%s%s needs a manual download (Nexus only allows automatic downloads for Premium accounts)", nexusFallbackPrefix, c.Name)
	}

	if err := toolinstall.DownloadExtractAs(links[0].URI, file.FileName, destDir); err != nil {
		return fmt.Errorf("install %s: %w", c.Name, err)
	}
	return nil
}

// pickMainFile chooses the file to install: the primary file if flagged, else
// the newest MAIN-category file, else the newest file overall.
func pickMainFile(f nexus.FilesResult) (nexus.FileInfo, bool) {
	var main, newest nexus.FileInfo
	haveMain, haveAny := false, false
	for _, fi := range f.Files {
		if fi.IsPrimary {
			return fi, true
		}
		if strings.EqualFold(fi.CategoryName, "MAIN") && fi.UploadedTimestamp >= main.UploadedTimestamp {
			main, haveMain = fi, true
		}
		if fi.UploadedTimestamp >= newest.UploadedTimestamp {
			newest, haveAny = fi, true
		}
	}
	if haveMain {
		return main, true
	}
	return newest, haveAny
}

// registerCatalogTool upserts a Config.Tools entry for a freshly-installed
// catalog tool (matched by kind), pointing it at exe.
func (a *App) registerCatalogTool(c toolinstall.Catalog, exe string) (store.Tool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return store.Tool{}, fmt.Errorf("storage unavailable")
	}
	for i := range a.cfg.Tools {
		if a.cfg.Tools[i].Kind == c.Kind {
			a.cfg.Tools[i].Exe = exe
			a.cfg.Tools[i].Name = c.Name
			a.cfg.Tools[i].UseVfs = c.UseVfs
			t := a.cfg.Tools[i]
			return t, a.store.SaveConfig(a.cfg)
		}
	}
	t := store.Tool{
		ID:     a.uniqueToolIDLocked(c.Name),
		Name:   c.Name,
		Kind:   c.Kind,
		Exe:    exe,
		UseVfs: c.UseVfs,
	}
	a.cfg.Tools = append(a.cfg.Tools, t)
	return t, a.store.SaveConfig(a.cfg)
}

// OpenToolNexusPage opens a catalog tool's Nexus mod page in the browser — the
// fallback when an automatic Nexus download isn't available.
func (a *App) OpenToolNexusPage(kind string) {
	if c, ok := toolinstall.ByKind(kind); ok && c.PageURL != "" {
		a.OpenURL(c.PageURL)
	}
}

// toolStoreDir returns the managed install directory for a tool kind, under the
// app's store root (global, independent of the mods folder).
func (a *App) toolStoreDir(kind string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.store == nil {
		return "", fmt.Errorf("storage unavailable")
	}
	return filepath.Join(a.store.Root(), "tools", kind), nil
}
