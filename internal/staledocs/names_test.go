package staledocs_test

import (
	"strconv"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/staledocs"
	"github.com/google/go-cmp/cmp"
)

// WHY: a path in backticks is one with a slash and no space, placeholder
// or wildcard, and a //go: comment is none. A domain type is an exported
// type of a file the program builds, and a module without a glossary
// defines none.
func TestNamesFindsWhatAgentsMDAndTheGlossariesGetWrong(t *testing.T) {
	dir := t.TempDir()
	write(t, dir+"/AGENTS.md", "- `cmd/notes/`, `a b/c`, `<m>/x`, `**/y`, `//go:build`\n- `pkg/slug/` and `notes mcp`\n")
	write(t, dir+"/cmd/notes/main.go", "package main\n")
	write(t, dir+"/internal/notes/GLOSSARY.md", "- **Note**: a note.\n")
	write(t, dir+"/internal/notes/internal/domain/note.go", "package domain\n\ntype Note struct{}\n\ntype title string\n\ntype (\n\tTag string\n)\n")
	write(t, dir+"/internal/notes/internal/domain/note_test.go", "package domain_test\n\ntype Fake struct{}\n")
	write(t, dir+"/internal/tags/internal/domain/tag.go", "package domain\n\ntype Label string\n")
	fs, err := staledocs.Names(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range fs {
		got = append(got, f.Rule+" "+f.File+":"+strconv.Itoa(f.Line))
	}
	want := []string{
		"agents-path AGENTS.md:2",
		"glossary internal/notes/internal/domain/note.go:8",
		"glossary internal/tags/internal/domain/tag.go:3",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("(-want +got):\n%s\n%v", diff, fs)
	}
}
