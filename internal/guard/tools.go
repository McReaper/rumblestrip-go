package guard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/mcp"
)

// WHY: an agent calls an MCP tool by its name, with the arguments its
// schema allows, reads the result its schema says, and trusts what it says
// it does: a change to any of them breaks the agents that use it, like an
// incompatible change to a library's API (E5). The programs list their
// tools themselves, at the base and at the head, as an agent's client
// would: no test or file the agent may change stands behind the compare.
func toolChanges(ctx context.Context, dir string, d Diff) (out []Finding, err error) {
	if !touchesTools(d) {
		return nil, nil
	}
	mod, err := readGoMod(dir)
	if err != nil {
		return nil, err
	}
	if u := newerGo(mod.goVersion); u != nil {
		return []Finding{unreadTools("", u.Reason)}, nil
	}
	old, err := os.MkdirTemp("", "rumblestrip-tools-*")
	if err != nil {
		return nil, fmt.Errorf("make the base's directory: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(old)) }()
	if err := (trees{head: dir, base: old}).extractBase(ctx, d.Base); err != nil {
		return nil, err
	}
	before, err := Servers(ctx, old)
	if err != nil {
		return nil, err
	}
	after, err := Servers(ctx, dir)
	if err != nil {
		return nil, err
	}
	return ToolChanges(before, after), nil
}

// ToolChanges returns what a change does to the tools each server lists,
// before and after it: a tool added or removed, an argument gained, lost
// or made required, what an argument or the arguments accept, the result,
// the effect. Each is the owner's to approve.
//
// WHY: a program that doesn't build fails the tests, and its tools are
// compared once it builds. One that builds but answers no list is the
// owner's, as what no check can read is.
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
		case !b.Built || !a.Built:
		case a.Unread != nil || b.Unread != nil:
			out = append(out, unreadTools(p, errors.Join(a.Unread, b.Unread).Error()))
		default:
			out = append(out, toolDiffs(p, b.Tools, a.Tools)...)
		}
	}
	return out
}

// WHY: what no check can read, the owner approves, as with the powers.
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

// WHY: a schema's words, its descriptions, titles and examples, tell an
// agent how to call the tool, and changing them breaks no call: the owner
// approves what a call may hold. A value an argument takes or defaults to
// is a value, whatever keys it holds, and an argument may be named like a
// keyword.
func canonical(schema any) string {
	data, err := json.Marshal(stripped(schema))
	if err != nil {
		return err.Error()
	}
	return string(data)
}

func stripped(v any) any {
	if list, ok := v.([]any); ok {
		out := make([]any, 0, len(list))
		for _, e := range list {
			out = append(out, stripped(e))
		}
		return out
	}
	schema, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := map[string]any{}
	for k, e := range schema {
		switch k {
		case "description", "title", "examples", "$comment":
		case "enum", "const", "default", "required":
			out[k] = e
		case "properties", "patternProperties", "$defs", "definitions", "dependentSchemas":
			out[k] = strippedEach(e)
		default:
			out[k] = stripped(e)
		}
	}
	return out
}

func strippedEach(v any) any {
	named, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := map[string]any{}
	for name, schema := range named {
		out[name] = stripped(schema)
	}
	return out
}
