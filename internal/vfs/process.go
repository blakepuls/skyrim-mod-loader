package vfs

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// Provider manages the vfs-provider.exe process (the DLL injector).
type Provider struct {
	binDir string // directory containing vfs-provider.exe and vfs-hook.dll
}

// NewProvider finds the VFS binaries directory.
// During development they live in the CMake build output; when shipped they
// are next to the app executable.
func NewProvider() (*Provider, error) {
	dir := findBinDir()
	if dir == "" {
		return nil, fmt.Errorf(
			"vfs-provider.exe not found — run 'make vfs' to build the VFS")
	}
	return &Provider{binDir: dir}, nil
}

// ProviderExe returns the absolute path to vfs-provider.exe.
func (p *Provider) ProviderExe() string {
	return filepath.Join(p.binDir, "vfs-provider.exe")
}

// BinDir is the directory holding the VFS binaries (and sibling sidecars such as
// sml-loot.exe + libloot.dll, which CMake/the app ship alongside the provider).
func (p *Provider) BinDir() string { return p.binDir }

// HookDll returns the absolute path to vfs-hook.dll.
func (p *Provider) HookDll() string {
	return filepath.Join(p.binDir, "vfs-hook.dll")
}

// Inject runs the provider to inject the hook DLL into the target process.
// targetExe is the process image name to scan for (e.g. "SkyrimSE.exe").
// Returns the combined stdout+stderr output from the provider.
func (p *Provider) Inject(targetExe string) (string, error) {
	cmd := exec.Command(p.ProviderExe(),
		"--dll", p.HookDll(),
		"--exe", targetExe,
	)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("provider exited with error: %w\n%s", err, out.String())
	}
	return out.String(), nil
}

// InjectPID injects into a specific PID instead of scanning by name.
func (p *Provider) InjectPID(pid uint32) (string, error) {
	cmd := exec.Command(p.ProviderExe(),
		"--dll", p.HookDll(),
		"--pid", fmt.Sprintf("%d", pid),
	)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("provider exited with error: %w\n%s", err, out.String())
	}
	return out.String(), nil
}

// LaunchWithDll starts exePath through vfs-provider so vfs-hook.dll is loaded
// before the target process entry point runs. When logFull is set, the game
// process inherits VFS_LOG_FULL=1 (through the provider, and the SKSE loader if
// present) so the hook logs every Data access instead of only modded namespaces.
func (p *Provider) LaunchWithDll(exePath string, logFull bool) (string, error) {
	return p.LaunchWithDllArgs(exePath, "", "", logFull)
}

// LaunchWithDllArgs is LaunchWithDll with explicit command-line arguments and a
// working directory. It's used to launch external modding tools (LOOT, xEdit,
// DynDOLOD, …) inside the VFS so they see the merged Data tree and active load
// order. args is the raw argument string passed to the tool (caller quotes as
// needed); workDir overrides the tool's working directory ("" = the exe's own
// folder, which is what most tools expect).
func (p *Provider) LaunchWithDllArgs(exePath, args, workDir string, logFull bool) (string, error) {
	cmdArgs := []string{
		"--launch", exePath,
		"--dll", p.HookDll(),
	}
	if args != "" {
		cmdArgs = append(cmdArgs, "--args", args)
	}
	if workDir != "" {
		cmdArgs = append(cmdArgs, "--workdir", workDir)
	}
	cmd := exec.Command(p.ProviderExe(), cmdArgs...)
	cmd.Dir = filepath.Dir(exePath)
	cmd.Env = os.Environ()
	if logFull {
		cmd.Env = append(cmd.Env, "VFS_LOG_FULL=1")
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("provider exited with error: %w\n%s", err, out.String())
	}
	return out.String(), nil
}

func findBinDir() string {
	// Check next to the app executable first (shipped layout)
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		if fileExists(filepath.Join(dir, "vfs-provider.exe")) {
			return dir
		}
	}

	// Dev layout: CMake puts binaries in {build}/{config}/
	candidates := []string{
		filepath.Join("vfs", "build", "Release", "Release"),
		filepath.Join("vfs", "build", "Debug", "Debug"),
		filepath.Join("vfs", "build", "Release", "Debug"),
		filepath.Join("vfs", "build", "Debug", "Release"),
		filepath.Join("vfs", "build", "x64", "Release"),
		filepath.Join("vfs", "build", "x64", "Debug"),
	}
	for _, rel := range candidates {
		if fileExists(filepath.Join(rel, "vfs-provider.exe")) {
			abs, _ := filepath.Abs(rel)
			return abs
		}
	}
	return ""
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
