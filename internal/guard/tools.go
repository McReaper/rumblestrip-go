package guard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/files"
	"github.com/McReaper/rumblestrip-go/internal/platform/mcp"
)

// WHY: an agent calls an MCP tool by its name and arguments, and trusts its
// result and effect: changing one breaks agents, like an API break (E5).
func toolChanges(ctx context.Context, c Change, d Diff) ([]Finding, error) {
	if !touchesTools(d) {
		return nil, nil
	}
	read := func() (Lists, error) { return listTools(ctx, c.Dir, d) }
	if c.ToolsFile != "" {
		read = func() (Lists, error) { return readLists(c.ToolsFile) }
	}
	lists, err := read()
	if err != nil {
		return nil, err
	}
	if lists.Unread != "" {
		return []Finding{unreadTools("", lists.Unread)}, nil
	}
	return ToolChanges(lists.Base, lists.Head), nil
}

// ListTools lists each program's MCP tools at base and in the working tree
// at dir, as a client would: it runs the change's code, so holds no token.
func ListTools(ctx context.Context, dir, base string) (Lists, error) {
	d, err := Read(ctx, dir, base)
	if err != nil || !touchesTools(d) {
		return Lists{}, err
	}
	return listTools(ctx, dir, d)
}

// WHY: the sheet's job holds a token the change's code must never read: a
// job without one hands it the lists, and no list is tools unread.
func readLists(file string) (Lists, error) {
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

// WHY: a directory with no go.mod builds no program.
func listTools(ctx context.Context, dir string, d Diff) (l Lists, err error) {
	mod, err := readGoMod(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return Lists{}, nil
	}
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

// ToolChanges returns what a change does to each server's tools, all the
// owner's. WHY: a program left unbuilt fails the tests; what no check can
// read, an answerless server or an unbuilt base, waits for the owner.
func ToolChanges(before, after []Server) []Finding {
	dirs := map[string]bool{}
	for _, s := range slices.Concat(before, after) {
		dirs[s.Dir] = true
	}
	var out []Finding
	for _, p := range slices.Sorted(maps.Keys(dirs)) {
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
	of := map[bool]string{true: " of " + program}[program != ""]
	return Finding{"protected-tools", program, 0, "E5: the MCP tools" + of + " can't be read (" + CodeSpan(reason) + "): so the owner approves the change before merge"}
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

// WHY: a tool comes from the code, its libraries or a file they embed.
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
			phrases = append(phrases, "a new tool, "+CodeSpan(name))
		case !isTool:
			phrases = append(phrases, "the "+CodeSpan(name)+" tool is removed")
		default:
			phrases = append(phrases, toolChange(name, b, a)...)
		}
	}
	out := make([]Finding, 0, len(phrases))
	for _, what := range phrases {
		out = append(out, Finding{"protected-tools", program, 0, "E5: " + what + ": an agent calls a tool by its name and arguments and trusts its result and its effect, so the owner approves a change to them before merge"})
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
	name = CodeSpan(name)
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
		name := CodeSpan(arg)
		switch {
		case !had && ar[arg]:
			out = append(out, tool+" gains a required argument "+name)
		case !had:
			out = append(out, tool+" gains an argument "+name)
		case !has:
			out = append(out, tool+" loses its argument "+name)
		case br[arg] != ar[arg]:
			out = append(out, tool+"'s argument "+name+" becomes "+map[bool]string{true: "required", false: "optional"}[ar[arg]])
		}
		if had && has && canonical(bs) != canonical(as) {
			out = append(out, tool+"'s argument "+name+" changes what it accepts")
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
	out := map[string]bool{}
	list, ok := schema["required"].([]any)
	for i := 0; ok && i < len(list); i++ {
		if name, isName := list[i].(string); isName {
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

// WHY: by the protocol's defaults, a tool stating nothing may destroy.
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
