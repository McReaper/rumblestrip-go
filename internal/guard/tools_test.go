package guard_test

import (
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/platform/mcp"
	"github.com/google/go-cmp/cmp"
)

func addNote() mcp.Tool {
	no := false
	return mcp.Tool{
		Name: "add_note",
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"title"},
			"examples": []any{map[string]any{"title": "Groceries"}},
			"properties": map[string]any{
				"title":       map[string]any{"type": "string", "description": "the note's title"},
				"description": map[string]any{"type": "string", "default": map[string]any{"title": "x"}},
			},
		},
		OutputSchema: map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string"}}},
		Annotations:  &mcp.Annotations{DestructiveHint: &no},
	}
}

func subjects(fs []guard.Finding) []string {
	var out []string
	for _, f := range fs {
		if f.File != "cmd/notes" || (f.Rule != "protected-tools" || !guard.NeedsApproval(f)) && f.Rule != "info-tools" {
			out = append(out, "not the owner's, in cmd/notes: "+f.Message())
		}
		out = append(out, f.Subject)
	}
	return out
}

func server(tools ...mcp.Tool) []guard.Server {
	return []guard.Server{{Dir: "cmd/notes", Built: true, Tools: tools}}
}

// WHY: what an agent's call may hold changes, in the owner's words, and
// an argument named like a schema's keyword is an argument. New words
// tell the agent how to call: the sheet shows them, nothing waits.
func TestEachChangeToAToolsCallIsTheOwnersInPlainWords(t *testing.T) {
	changed := addNote()
	changed.InputSchema = map[string]any{
		"type": "object", "additionalProperties": true,
		"examples": []any{map[string]any{"title": "Milk"}},
		"required": []any{"tags"},
		"properties": map[string]any{
			"title":       map[string]any{"type": "integer", "description": "the title, in another word"},
			"description": map[string]any{"type": "string", "default": map[string]any{"title": "y"}},
			"tags":        map[string]any{"type": "array"},
		},
	}
	changed.OutputSchema = map[string]any{"type": "object"}
	changed.Annotations = nil
	got := subjects(guard.ToolChanges(server(addNote()), server(changed, mcp.Tool{Name: "list_notes"})))
	want := []string{
		"the `add_note` tool's argument `description` changes what it accepts",
		"the `add_note` tool gains a required argument `tags`",
		"the `add_note` tool's argument `title` becomes optional",
		"the `add_note` tool's argument `title` changes what it accepts",
		"the `add_note` tool's arguments change what they accept",
		"the `add_note` tool's result changes",
		"the `add_note` tool's effect moves from adding only to overwriting or deleting",
		"a new tool, `list_notes`",
		"the `add_note` tool's argument `title` now reads `the title, in another word`",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
	reworded := addNote()
	reworded.Description = "Adds a note."
	reworded.InputSchema["examples"] = []any{map[string]any{"title": "Bread"}}
	reworded.InputSchema["required"] = []any{"title"}
	fs := guard.ToolChanges(server(addNote()), server(reworded))
	if len(fs) != 1 || guard.NeedsApproval(fs[0]) || !guard.Informs(fs[0]) || len(guard.Blocking(fs, true)) != 0 ||
		fs[0].Subject != "the `add_note` tool's description now reads `Adds a note.`" {
		t.Errorf("a new description and example: %v; want the description, for information", fs)
	}
}

// WHY: the names an object requires and the values an enum allows are
// sets, in any order, however deep in the schema.
func TestASetReorderedIsNoChange(t *testing.T) {
	before, after := addNote(), addNote()
	before.OutputSchema = map[string]any{"properties": map[string]any{"kind": map[string]any{"enum": []any{"a", "b"}}}, "required": []any{"id", "kind"}}
	after.OutputSchema = map[string]any{"properties": map[string]any{"kind": map[string]any{"enum": []any{"b", "a"}}}, "required": []any{"kind", "id"}}
	if got := guard.ToolChanges(server(before), server(after)); len(got) != 0 {
		t.Errorf("a reordered enum and required: %v", got)
	}
}

// WHY: a server gone, or a program that stops serving, takes its tools
// with it; one the change leaves unbuilt fails the tests; a base that
// doesn't build, or a server that answers nothing, hides what changed.
func TestAServerGoneRemovesItsToolsAndOneThatAnswersNothingIsTheOwners(t *testing.T) {
	if got := subjects(guard.ToolChanges(server(addNote()), nil)); !cmp.Equal(got, []string{"the `add_note` tool is removed"}) {
		t.Errorf("a server gone: %v", got)
	}
	broken := []guard.Server{{Dir: "cmd/notes"}}
	if got := guard.ToolChanges(server(addNote()), broken); len(got) != 0 {
		t.Errorf("a program that doesn't build: %v", got)
	}
	want := []string{"the MCP tools of cmd/notes can't be read (`it doesn't build at the base`)"}
	if got := subjects(guard.ToolChanges(broken, server(addNote()))); !cmp.Equal(got, want) {
		t.Errorf("a base that doesn't build: %v", got)
	}
	silent := []guard.Server{{Dir: "cmd/notes", Built: true, Unread: "exit 2"}}
	want = []string{"the MCP tools of cmd/notes can't be read (`exit 2`)"}
	if got := subjects(guard.ToolChanges(server(addNote()), silent)); !cmp.Equal(got, want) {
		t.Errorf("a server that answers nothing: %v", got)
	}
}
