package guard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/files"
	"github.com/McReaper/rumblestrip-go/internal/platform/mcp"
)

// WHY: an agent calls an MCP tool by its name, with the arguments its
// schema allows, and trusts its result and its effect: a change to any of
// them breaks the agents that use it, like a library's API break (E5).
func toolChanges(ctx context.Context, c Change, d Diff) ([]Finding, error) {
	if !touchesTools(d) {
		return nil, nil
	}
	lists, err := readLists(c.ToolsFile)
	if c.ToolsFile == "" {
		lists, err = listTools(ctx, c.Dir, d)
	}
	if err != nil {
		return nil, err
	}
	if lists.Unread != "" {
		return []Finding{unreadTools("", lists.Unread)}, nil
	}
	return ToolChanges(lists.Base, lists.Head), nil
}

// ListTools lists the MCP tools of each program of the change from base to
// the working tree at dir, built at the base and the head, as an agent's
// client would. It runs the change's code: only where no token is at hand.
func ListTools(ctx context.Context, dir, base string) (Lists, error) {
	d, err := Read(ctx, dir, base)
	if err != nil || !touchesTools(d) {
		return Lists{}, err
	}
	return listTools(ctx, dir, d)
}

// WHY: the review sheet's job holds a token the change's code must never
// read: a job without one hands it the lists, and none is tools unread.
func readLists(file string) (Lists, error) {
	if file == "" {
		return Lists{}, nil
	}
	data, err := files.ReadIn(filepath.Dir(file), filepath.Base(file))
	if err != nil {
		return Lists{}, fmt.Errorf("read the tools' lists: %w", err)
	}
	var l Lists
	if json.Unmarshal(data, &l) != nil {
		l = Lists{Unread: "no list came from the job that runs the programs"}
	}
	return l, nil
}

func listTools(ctx context.Context, dir string, d Diff) (l Lists, err error) {
	mod, err := readGoMod(dir)
	if err != nil {
		return Lists{}, err
	}
	if u := newerGo(mod.goVersion); u != nil {
		return Lists{Unread: u.Reason}, nil
	}
	old, err := os.MkdirTemp("", "rumblestrip-tools-*")
	if err != nil {
		return Lists{}, fmt.Errorf("make the base's directory: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(old)) }()
	if err := (trees{head: dir, base: old}).extractBase(ctx, d.Base); err != nil {
		return Lists{}, err
	}
	if l.Base, err = Servers(ctx, old); err != nil {
		return Lists{}, err
	}
	l.Head, err = Servers(ctx, dir)
	return l, err
}

// ToolChanges returns what a change does to the tools each server lists,
// each the owner's to approve.
//
// WHY: a program the change leaves unbuilt fails the tests. What no check
// can read is the owner's, as the powers are: a server that answers no
// list, or a base that doesn't build.
func ToolChanges(before, after []Server) []Finding {
	var dirs []string
	for _, s := range slices.Concat(before, after) {
		dirs = append(dirs, s.Dir)
	}
	slices.Sort(dirs)
	var out []Finding
	for _, p := range slices.Compact(dirs) {
		b, a := serverAt(before, p), serverAt(after, p)
		switch {
		case !b.Built:
			out = append(out, unreadTools(p, "it doesn't build at the base"))
		case !a.Built:
		case a.Unread != "" || b.Unread != "":
			out = append(out, unreadTools(p, strings.TrimSpace(a.Unread+" "+b.Unread)))
		default:
			out = append(out, toolDiffs(p, b.Tools, a.Tools)...)
		}
	}
	return out
}

func unreadTools(program, reason string) Finding {
	tools := "the MCP tools"
	if program != "" {
		tools += " of " + program
	}
	return Finding{"protected-tools", program, 0, "E5: " + tools + " can't be read (" + reason + "): so the owner approves the change before merge"}
}

// WHY: a program that serves no tool on one side lists none there.
func serverAt(servers []Server, dir string) Server {
	for _, s := range servers {
		if s.Dir == dir {
			return s
		}
	}
	return Server{Dir: dir, Built: true}
}

// WHY: a tool comes from the code, its libraries and any file the code
// embeds: only a test, a doc or the spec changes none.
func touchesTools(d Diff) bool {
	return slices.ContainsFunc(d.Files, func(f File) bool {
		return !isTestFile(f.Path) && path.Ext(f.Path) != ".md" && !strings.HasPrefix(f.Path, specDir)
	})
}

func toolDiffs(program string, before, after []mcp.Tool) []Finding {
	old, now := byName(before), byName(after)
	var phrases []string
	for _, name := range keys(old, now) {
		b, wasTool := old[name]
		a, isTool := now[name]
		switch {
		case !wasTool:
			phrases = append(phrases, "a new tool, "+name)
		case !isTool:
			phrases = append(phrases, "the "+name+" tool is removed")
		default:
			phrases = append(phrases, toolChange(name, b, a)...)
		}
	}
	out := make([]Finding, 0, len(phrases))
	for _, what := range phrases {
		out = append(out, Finding{
			"protected-tools", program, 0,
			"E5: " + what + ": an agent calls a tool by its name and arguments and trusts its result and its effect, so the owner approves a change to them before merge",
		})
	}
	return out
}

func byName(tools []mcp.Tool) map[string]mcp.Tool {
	out := map[string]mcp.Tool{}
	for _, t := range tools {
		out[t.Name] = t
	}
	return out
}

func keys[V any](a, b map[string]V) []string {
	out := slices.AppendSeq(slices.Collect(maps.Keys(a)), maps.Keys(b))
	slices.Sort(out)
	return slices.Compact(out)
}

func toolChange(name string, b, a mcp.Tool) []string {
	out := argumentChanges("the "+name+" tool", b.InputSchema, a.InputSchema)
	if canonical(withoutArguments(b.InputSchema)) != canonical(withoutArguments(a.InputSchema)) {
		out = append(out, "the "+name+" tool's arguments change what they accept")
	}
	if canonical(b.OutputSchema) != canonical(a.OutputSchema) {
		out = append(out, "the "+name+" tool's result changes")
	}
	if effect(b) != effect(a) {
		out = append(out, "the "+name+" tool's effect moves from "+effect(b)+" to "+effect(a))
	}
	return out
}

func argumentChanges(tool string, b, a map[string]any) []string {
	bp, ap := properties(b), properties(a)
	br, ar := required(b), required(a)
	var out []string
	for _, arg := range keys(bp, ap) {
		bs, had := bp[arg]
		as, has := ap[arg]
		switch {
		case !had && ar[arg]:
			out = append(out, tool+" gains a required argument "+arg)
		case !had:
			out = append(out, tool+" gains an argument "+arg)
		case !has:
			out = append(out, tool+" loses its argument "+arg)
		case br[arg] != ar[arg]:
			out = append(out, tool+"'s argument "+arg+" becomes "+map[bool]string{true: "required", false: "optional"}[ar[arg]])
		}
		if had && has && canonical(bs) != canonical(as) {
			out = append(out, tool+"'s argument "+arg+" changes what it accepts")
		}
	}
	return out
}

func properties(schema map[string]any) map[string]any {
	if p, ok := schema["properties"].(map[string]any); ok {
		return p
	}
	return nil
}

func required(schema map[string]any) map[string]bool {
	list, ok := schema["required"].([]any)
	out := map[string]bool{}
	if !ok {
		return out
	}
	for _, e := range list {
		if name, ok := e.(string); ok {
			out[name] = true
		}
	}
	return out
}

func withoutArguments(schema map[string]any) map[string]any {
	out := maps.Clone(schema)
	delete(out, "properties")
	delete(out, "required")
	return out
}

// WHY: the protocol's defaults: a tool that states nothing may overwrite
// or delete.
func effect(t mcp.Tool) string {
	switch a := t.Annotations; {
	case a == nil:
	case a.ReadOnlyHint:
		return "reading only"
	case a.DestructiveHint != nil && !*a.DestructiveHint:
		return "adding only"
	}
	return "overwriting or deleting"
}

func canonical(schema any) string {
	data, err := json.Marshal(schema)
	if err != nil {
		return err.Error()
	}
	return string(data)
}
