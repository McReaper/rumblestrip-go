package guard_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/McReaper/rumblestrip-go/internal/guard"
)

func subjects(fs []guard.Finding) []string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		if !guard.NeedsApproval(f) {
			out = append(out, "not the owner's: "+f.Subject)
			continue
		}
		out = append(out, f.Subject)
	}
	return out
}

const opPackage = `package op

import "context"

type Effect int

const (
	ReadOnly Effect = iota + 1
	Additive
	Destructive
)

type Op[A, O any] struct {
	Name   string
	Effect Effect
	Run    func(context.Context, A) (O, error)
}
`

const addSlice = `package add

import (
	"context"

	"example.com/app/internal/platform/op"
)

type Args struct {
	Title  string ` + "`json:\"title\"`" + `
	Body   string ` + "`json:\"body,omitempty\"`" + `
	secret int
}

type Out struct {
	ID   string   ` + "`json:\"id\"`" + `
	Tags []string ` + "`json:\"tags,omitempty\"`" + `
}

type other struct{ Name string }

func Op() op.Op[Args, Out] {
	_ = other{Name: "not a tool"}
	return op.Op[Args, Out]{Name: "add_note", Effect: op.Additive, Run: run}
}

func run(context.Context, Args) (Out, error) { return Out{}, nil }
`

func module(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files["go.mod"] = "module example.com/app\n\ngo 1.25\n"
	for name, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// WHY: a tool is an op.Op literal of the module's own code: its Name, its
// Effect, and the JSON fields of its arguments and result, read without
// running anything. A module that doesn't type-check can't be read.
func TestToolsReadsEachOperationFromTheCode(t *testing.T) {
	dir := module(t, map[string]string{"internal/platform/op/op.go": opPackage, "internal/notes/internal/add/add.go": addSlice})
	got, err := guard.Tools(dir)
	want := map[string]guard.Tool{"add_note": {
		Dir: "internal/notes/internal/add", Effect: "adding only",
		Args:   map[string]guard.Arg{"title": {Type: "string", Required: true}, "body": {Type: "string"}},
		Result: "{id string, tags? []string}",
	}}
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("Tools = %v (-want +got):\n%s", err, diff)
	}
	broken := module(t, map[string]string{"a/a.go": "package a\n\nvar A = missing\n"})
	if got, err := guard.Tools(broken); err == nil {
		t.Errorf("Tools of a module that doesn't type-check = %v, nil; want an error", got)
	}
}

// WHY: what an agent's call may hold, what it gets back and what the tool
// may do change, each in the owner's words.
func TestEachChangeToAToolsCallIsTheOwnersInPlainWords(t *testing.T) {
	before := map[string]guard.Tool{
		"add_note":  {Dir: "internal/notes/internal/add", Effect: "adding only", Args: map[string]guard.Arg{"title": {Type: "string", Required: true}, "body": {Type: "string"}}, Result: "{id string}"},
		"list_note": {Dir: "internal/notes/internal/list", Effect: "reading only"},
	}
	after := map[string]guard.Tool{
		"add_note":   {Dir: "internal/notes/internal/add", Effect: "overwriting or deleting", Args: map[string]guard.Arg{"title": {Type: "int"}, "tags": {Type: "[]string", Required: true}}, Result: "{id string, created string}"},
		"find_notes": {Dir: "internal/notes/internal/list", Effect: "reading only"},
	}
	want := []string{
		"the `add_note` tool loses its argument `body`",
		"the `add_note` tool gains a required argument `tags`",
		"the `add_note` tool's argument `title` becomes optional",
		"the `add_note` tool's argument `title` changes what it accepts",
		"the `add_note` tool's result changes",
		"the `add_note` tool's effect moves from adding only to overwriting or deleting",
		"a new tool, `find_notes`",
		"the `list_note` tool is removed",
	}
	if diff := cmp.Diff(want, subjects(guard.ToolChanges(before, after))); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
	if got := guard.ToolChanges(after, after); len(got) != 0 {
		t.Errorf("no change: %v", got)
	}
}
