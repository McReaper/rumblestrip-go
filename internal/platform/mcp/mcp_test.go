package mcp_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/platform/mcp"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// WHY: the template's program is a real server, built with the MCP
// library apps use: the tools it lists are what any client sees.
func TestToolsListsWhatTheServerServes(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "notes")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", bin, "./cmd/notes")
	build.Dir = filepath.Join("..", "..", "..", "template")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	home := t.TempDir()
	tools, err := mcp.Tools(t.Context(), run.Cmd{Dir: home, Env: []string{"NOTES_DATA_DIR=" + home}, Argv: []string{bin, "mcp"}})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]mcp.Tool{}
	for _, tool := range tools {
		byName[tool.Name] = tool
	}
	if list, add := byName["list_notes"], byName["add_note"]; len(tools) != 2 || list.Annotations == nil || !list.Annotations.ReadOnlyHint || add.InputSchema["properties"] == nil {
		t.Errorf("tools = %+v, want add_note with its arguments and list_notes, which only reads", tools)
	}
}

// WHY: what speaks no MCP, stops before it answers, or never answers is
// an error that says so, in time, with the server's last words.
func TestAServerThatAnswersNoListIsAnError(t *testing.T) {
	for _, c := range []struct {
		cmd  run.Cmd
		says string
	}{
		{run.Cmd{Argv: []string{"go", "version"}}, "the server answered no initialize: invalid character 'g'"},
		{run.Cmd{Argv: []string{"go", "nosuchcommand"}}, "it stopped before it listed them: exit 2; it said Run 'go help' for usage."},
		{run.Cmd{Argv: []string{"cat"}, Timeout: time.Second}, "it stopped before it listed them: cat: stopped after 1s, its deadline"},
	} {
		tools, err := mcp.Tools(t.Context(), c.cmd)
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%v: %v, %v; want an error saying %q", c.cmd.Argv, tools, err, c.says)
		}
	}
}
