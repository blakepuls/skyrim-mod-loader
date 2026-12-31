package vfs

import (
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// FindProcessByName returns the PID of the first running process whose image
// name matches exeName (case-insensitive), or 0 if not found.
func FindProcessByName(exeName string) uint32 {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(snap)

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return 0
	}
	for {
		name := windows.UTF16ToString(pe.ExeFile[:])
		if strings.EqualFold(name, exeName) {
			return pe.ProcessID
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			return 0
		}
	}
}

// WaitForProcess polls for a process by image name until it appears or the
// timeout elapses. Returns the PID, or 0 on timeout.
func WaitForProcess(exeName string, timeout time.Duration) uint32 {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if pid := FindProcessByName(exeName); pid != 0 {
			return pid
		}
		time.Sleep(250 * time.Millisecond)
	}
	return 0
}

// TerminateProcess forcibly ends the process with the given PID. A non-existent
// or already-exited process is treated as success.
func TerminateProcess(pid uint32) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		if !IsProcessAlive(pid) {
			return nil
		}
		return err
	}
	defer windows.CloseHandle(h)
	if err := windows.TerminateProcess(h, 1); err != nil {
		if !IsProcessAlive(pid) {
			return nil
		}
		return err
	}
	return nil
}

// IsProcessAlive reports whether the PID refers to a still-running process.
func IsProcessAlive(pid uint32) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == 259 // STILL_ACTIVE
}
