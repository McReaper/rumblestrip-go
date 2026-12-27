// Package gobuild builds a module's programs, those under cmd/, as people
// install them, and runs one as its user would, on a machine of their own.
package gobuild

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// Program is one program of the module at Module: its directory from the
// module's root, like cmd/notes, and whether it links the MCP library, so
// serves tools with its mcp command.
type Program struct {
	Module string
	Dir    string
	MCP    bool
}

// WHY: apps serve their tools with one MCP library (ADR 2), so a program
// that imports it, anywhere in what it builds, is a server.
const sdk = "github.com/modelcontextprotocol/go-sdk/mcp"

// Programs lists the programs of the module at dir.
//
// WHY: go list names each program under cmd/ with every package it builds
// from, so one that reaches the MCP library through any package is found.
func Programs(ctx context.Context, dir string) ([]Program, error) {
	list, err := goOutput(ctx, dir, "list", "-e", "-f",
		`{{if eq .Name "main"}}{{.Module.Path}} {{.ImportPath}}{{range .Deps}} {{.}}{{end}}{{"\n"}}{{end}}`, "./cmd/...")
	if err != nil {
		return nil, err
	}
	var out []Program
	for line := range strings.Lines(list) {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if p, ok := strings.CutPrefix(fields[1], fields[0]+"/"); ok {
			out = append(out, Program{Module: dir, Dir: p, MCP: slices.Contains(fields[2:], sdk)})
		}
	}
	return out, nil
}

// Build builds p into the directory out and returns the file, or "" when
// p doesn't build: go test and go vet say why.
//
// WHY: version control stamps nothing its users see, and git may not read
// a checkout mounted from another machine.
func (p Program) Build(ctx context.Context, out string) (string, error) {
	bin := filepath.Join(out, strings.ReplaceAll(p.Dir, "/", "-"))
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	built, err := run.Command(ctx, p.Module, "go", "build", "-buildvcs=false", "-o", bin, "./"+p.Dir)
	if err != nil || built.Code != 0 {
		return "", err
	}
	return bin, nil
}

// Fresh is the command that runs bin, the change's own program, with args
// for a minute at most, as on a machine of its own: with PATH and none of
// the caller's other variables, its tokens say, and its home, data, cache
// and temporary directories in home.
func Fresh(home, bin string, args ...string) run.Cmd {
	env := []string{"PATH=" + os.Getenv("PATH"), "SYSTEMROOT=" + os.Getenv("SYSTEMROOT")}
	for _, k := range []string{
		"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "TMPDIR", "TEMP", "TMP",
		"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME",
	} {
		env = append(env, k+"="+home)
	}
	return run.Cmd{Dir: home, Env: env, Argv: append([]string{bin}, args...), Timeout: time.Minute, Foreign: true}
}

func goOutput(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := run.Command(ctx, dir, append([]string{"go"}, args...)...)
	if err != nil {
		return "", err
	}
	if out.Code != 0 {
		return "", fmt.Errorf("go %s: exit %d: %s", strings.Join(args, " "), out.Code, strings.TrimSpace(string(out.Stderr)))
	}
	return strings.TrimSpace(string(out.Stdout)), nil
}
