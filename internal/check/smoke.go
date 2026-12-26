package check

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/gobuild"
	"github.com/McReaper/rumblestrip-go/internal/platform/mcp"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// WHY: the gates judge the code, not the program people run, which can
// pass every test and fail at startup; and a smoke test of the app's own
// is one the agent may weaken or delete (M6). So Rumblestrip builds each
// program and runs it as its users do: a person asks for its help, and an
// agent's client asks an MCP server for its tools. A program that doesn't
// build is go test's to report.
func smokeFindings(ctx context.Context, dir string) (out []string, err error) {
	progs, err := gobuild.Programs(ctx, dir)
	if err != nil || len(progs) == 0 {
		return nil, err
	}
	scratch, err := os.MkdirTemp("", "rumblestrip-smoke-*")
	if err != nil {
		return nil, fmt.Errorf("make the programs' directory: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(scratch)) }()
	for _, p := range progs {
		found, err := smoke(ctx, p, scratch)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	return out, nil
}

func smoke(ctx context.Context, p gobuild.Program, scratch string) ([]string, error) {
	bin, err := p.Build(ctx, scratch)
	if err != nil || bin == "" {
		return nil, err
	}
	home, err := os.MkdirTemp(scratch, "home-*")
	if err != nil {
		return nil, fmt.Errorf("make %s's home: %w", p.Dir, err)
	}
	name, out := path.Base(p.Dir), []string{}
	help, err := run.Run(ctx, gobuild.Fresh(home, bin, "--help"))
	if err != nil || help.Code != 0 {
		out = append(out, fmt.Sprintf("%s:0: smoke: M6: %s --help %s: the program people run must start and answer; fix what stops it",
			p.Dir, name, stopped(help, err)))
	}
	if !p.MCP {
		return out, nil
	}
	switch tools, err := mcp.Tools(ctx, gobuild.Fresh(home, bin, "mcp")); {
	case err != nil:
		out = append(out, fmt.Sprintf("%s:0: smoke: M6: %s mcp lists no tools, %s: an agent's client can't use the server; fix what stops it",
			p.Dir, name, err))
	case len(tools) == 0:
		out = append(out, fmt.Sprintf("%s:0: smoke: M6: %s mcp serves no tool: an agent finds nothing to call; register the module's tools",
			p.Dir, name))
	}
	return out, nil
}

// WHY: the owner reads how the program stopped, and its last words.
func stopped(o run.Output, err error) string {
	if err != nil {
		return "answers nothing (" + err.Error() + ")"
	}
	said := ""
	if lines := strings.Split(strings.TrimSpace(string(o.Stderr)), "\n"); lines[len(lines)-1] != "" {
		said = " (it said " + lines[len(lines)-1] + ")"
	}
	return fmt.Sprintf("exits %d%s", o.Code, said)
}
