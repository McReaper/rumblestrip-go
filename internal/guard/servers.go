package guard

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/McReaper/rumblestrip-go/internal/platform/gobuild"
	"github.com/McReaper/rumblestrip-go/internal/platform/mcp"
)

// Server is a program serving MCP tools, from the module's root, like
// cmd/notes: the tools it lists, or why they can't be read, or not Built.
type Server struct {
	Dir    string     `json:"dir"`
	Built  bool       `json:"built"`
	Tools  []mcp.Tool `json:"tools"`
	Unread string     `json:"unread,omitempty"`
}

// Lists are the servers at a change's base and head, or why none is read.
type Lists struct {
	Base   []Server `json:"base"`
	Head   []Server `json:"head"`
	Unread string   `json:"unread,omitempty"`
}

// Servers builds each program of the module at dir that serves MCP tools,
// starts it as an agent's client would, with its mcp command, and asks it
// for its tools.
func Servers(ctx context.Context, dir string) (out []Server, err error) {
	progs, err := gobuild.Programs(ctx, dir)
	if err != nil || !slices.ContainsFunc(progs, func(p gobuild.Program) bool { return p.MCP }) {
		return nil, err
	}
	scratch, err := os.MkdirTemp("", "rumblestrip-servers-*")
	if err != nil {
		return nil, fmt.Errorf("make the programs' directory: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(scratch)) }()
	for _, p := range progs {
		if !p.MCP {
			continue
		}
		s, err := serve(ctx, p, scratch)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func serve(ctx context.Context, p gobuild.Program, scratch string) (Server, error) {
	bin, err := p.Build(ctx, scratch)
	if err != nil || bin == "" {
		return Server{Dir: p.Dir}, err
	}
	home, err := os.MkdirTemp(scratch, "home-*")
	if err != nil {
		return Server{}, fmt.Errorf("make %s's home: %w", p.Dir, err)
	}
	s := Server{Dir: p.Dir, Built: true}
	if s.Tools, err = mcp.Tools(ctx, gobuild.Fresh(home, bin, "mcp")); err != nil {
		s.Unread = err.Error()
	}
	return s, nil
}
