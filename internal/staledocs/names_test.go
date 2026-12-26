package staledocs_test

import (
	"strconv"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/staledocs"
	"github.com/google/go-cmp/cmp"
)

// WHY: a path in backticks is relative, its first segment at the module's
// root, with no space, placeholder or wildcard: a //go: comment, a URL, a
// package's path, a branch or a home path is none, and a :line is no part. A domain type is an exported
// type of a file the program builds, and a module without a glossary
// defines none.
func TestNamesFindsWhatAgentsMDAndTheGlossariesGetWrong(t *testing.T) {
	dir := t.TempDir()
	write(t, dir+"/AGENTS.md", "- `cmd/notes/`, `a b/c`, `<m>/x`, `**/y`, `//go:build`, `cmd/notes/main.go:12`\n"+
		"- `cmd/gone/` and `notes mcp`\n"+
		"- `./...`, `github.com/spf13/cobra`, `https://example.com/x`, `feat/notes`, `application/json`, `~/.config/notes`, `/etc/hosts`, `-o/x`\n")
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
