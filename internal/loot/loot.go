// Package loot drives libloot (via the sml-loot.exe sidecar) to sort a Skyrim
// load order the same way the LOOT app would — applying the community masterlist
// plus the user's rules — without showing a LOOT window. The native sidecar is
// built from vfs/loot/main.cpp and links the vendored prebuilt libloot.dll;
// keeping it out-of-process avoids mixing libloot's MSVC C++ ABI into the Go
// (MinGW/CGO) binary.
package loot

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

// Plugin is one plugin to sort: its filename plus the absolute path to the real
// file (plugins live across mod folders, the overwrite, and the game's Data).
type Plugin struct {
	Name string
	Path string
}

// Request is a single sort invocation.
type Request struct {
	GamePath   string   // game root (dir containing SkyrimSE.exe)
	LocalPath  string   // %LOCALAPPDATA%\Skyrim Special Edition
	Masterlist string   // optional masterlist.yaml path
	Prelude    string   // optional masterlist prelude path
	Userlist   string   // optional userlist.yaml path
	Plugins    []Plugin // current load order
}

// Requirement is a file the masterlist says a plugin needs but that isn't
// installed — the actionable "you're missing this mod" signal. Detail is the
// masterlist's CommonMark blurb (often naming where to get it); URL is the first
// link found in it, if any.
type Requirement struct {
	Name     string // the missing file/plugin
	NeededBy string // plugin that requires it
	Detail   string // masterlist display/detail text
	URL      string // first URL extracted from Detail, or ""
}

// Result is the sorted order, any human-readable warnings libloot emitted, and
// the unsatisfied masterlist requirements found during the sort.
type Result struct {
	Order        []string
	Messages     []string
	Requirements []Requirement
}

// urlRe matches an http(s) URL; trailing markdown/sentence punctuation is
// trimmed off separately since masterlist detail is CommonMark.
var urlRe = regexp.MustCompile(`https?://[^\s)]+`)

func extractURL(s string) string {
	m := urlRe.FindString(s)
	return strings.TrimRight(m, ").,;\"'")
}

// parseStdout turns the sidecar's line protocol into a Result, returning any
// fatal ERROR line's text separately.
func parseStdout(s string) (Result, string) {
	var res Result
	var fatal string
	sc := bufio.NewScanner(strings.NewReader(s))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		tag, rest, _ := strings.Cut(sc.Text(), "\t")
		switch tag {
		case "ORDER":
			res.Order = append(res.Order, rest)
		case "MSG":
			res.Messages = append(res.Messages, rest)
		case "REQ":
			// REQ\t<neededBy>\t<name>\t<detail>
			neededBy, r2, ok1 := strings.Cut(rest, "\t")
			name, detail, _ := strings.Cut(r2, "\t")
			if ok1 && name != "" {
				res.Requirements = append(res.Requirements, Requirement{
					Name:     name,
					NeededBy: neededBy,
					Detail:   detail,
					URL:      extractURL(detail),
				})
			}
		case "ERROR":
			fatal = rest
		}
	}
	return res, fatal
}

// Sort runs the sidecar at exePath against req and returns the sorted order.
func Sort(ctx context.Context, exePath string, req Request) (Result, error) {
	var in bytes.Buffer
	writeLine := func(parts ...string) { in.WriteString(strings.Join(parts, "\t") + "\n") }

	writeLine("GAME", req.GamePath)
	writeLine("LOCAL", req.LocalPath)
	if req.Masterlist != "" {
		writeLine("MASTERLIST", req.Masterlist)
		if req.Prelude != "" {
			writeLine("PRELUDE", req.Prelude)
		}
	}
	if req.Userlist != "" {
		writeLine("USERLIST", req.Userlist)
	}
	for _, p := range req.Plugins {
		writeLine("PLUGIN", p.Name, p.Path)
	}

	cmd := exec.CommandContext(ctx, exePath)
	cmd.Stdin = &in
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut

	runErr := cmd.Run()

	res, fatal := parseStdout(out.String())

	if fatal != "" {
		return res, fmt.Errorf("libloot: %s", fatal)
	}
	if runErr != nil {
		detail := strings.TrimSpace(errOut.String())
		if detail == "" {
			detail = runErr.Error()
		}
		return res, fmt.Errorf("sml-loot failed: %s", detail)
	}
	if len(res.Order) == 0 {
		return res, fmt.Errorf("sml-loot returned no order")
	}
	return res, nil
}
