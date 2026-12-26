package guard_test

import (
	"errors"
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
		if f.File != "cmd/notes" || f.Rule != "protected-tools" || !f.NeedsApproval() {
			out = append(out, "not the owner's, in cmd/notes: "+f.Message)
		}
		out = append(out, f.Subject())
	}
	return out
}

func server(tools ...mcp.Tool) []guard.Server {
	return []guard.Server{{Dir: "cmd/notes", Built: true, Tools: tools}}
}

// WHY: what an agent's call may hold changes, in the owner's words; what
// tells the agent how to call, a description or an example, changes none,
// and an argument named like a schema's keyword is an argument.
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
		"the add_note tool's argument description changes what it accepts",
		"the add_note tool gains a required argument tags",
		"the add_note tool's argument title becomes optional",
		"the add_note tool's argument title changes what it accepts",
		"the add_note tool's arguments change what they accept",
		"the add_note tool's result changes",
		"the add_note tool's effect moves from adding only to overwriting or deleting",
		"a new tool, list_notes",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
	reworded := addNote()
	reworded.InputSchema["examples"] = []any{map[string]any{"title": "Bread"}}
	if got := guard.ToolChanges(server(addNote()), server(reworded)); len(got) != 0 {
		t.Errorf("a new example is no change to a call: %v", got)
	}
}

// WHY: a server gone, or a program that stops serving, takes its tools
// with it; one that doesn't build fails the tests, and its tools wait for
// a build; one that builds and answers nothing hides what changed.
func TestAServerGoneRemovesItsToolsAndOneThatAnswersNothingIsTheOwners(t *testing.T) {
	if got := subjects(guard.ToolChanges(server(addNote()), nil)); !cmp.Equal(got, []string{"the add_note tool is removed"}) {
		t.Errorf("a server gone: %v", got)
	}
	broken := []guard.Server{{Dir: "cmd/notes"}}
	if got := guard.ToolChanges(server(addNote()), broken); len(got) != 0 {
		t.Errorf("a program that doesn't build: %v", got)
	}
	silent := []guard.Server{{Dir: "cmd/notes", Built: true, Unread: errors.New("exit 2")}}
	want := []string{"the MCP tools of cmd/notes can't be read (exit 2)"}
	if got := subjects(guard.ToolChanges(server(addNote()), silent)); !cmp.Equal(got, want) {
		t.Errorf("a server that answers nothing: %v", got)
	}
}
