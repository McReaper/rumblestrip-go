package launch_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const appEnv = `eval "$("/home/dev/.cache/rumblestrip/` + pin + `/rumblestrip" app env 2>/dev/null || echo export GH_TOKEN=rumblestrip-no-app-token GITHUB_TOKEN=rumblestrip-no-app-token)"`

// WHY: the hook before each of the agent's commands has it act as the
// App: Claude Code runs the command the hook answers, the App's
// environment first, then the agent's command, every other field as the
// agent gave it.
func TestTheAgentsCommandsActAsTheApp(t *testing.T) {
	r := newRig(t).pulled()
	got := r.run(t, `{"tool_name":"Bash","tool_input":{"command":"gh pr create --title \"a\"","description":"Open it","timeout":60000}}`, "hook", "pre-tool")
	want := map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName": "PreToolUse",
		"updatedInput":  map[string]any{"command": appEnv + `; gh pr create --title "a"`, "description": "Open it", "timeout": 60000.0},
	}}
	if diff := cmp.Diff(want, updated(t, got.out)); got.code != 0 || diff != "" {
		t.Errorf("a command ended %d %q, and Claude Code runs (-want +got):\n%s", got.code, got.err, diff)
	}
}

// WHY: what isn't the agent's command runs as it came: an edit, a command
// the check refuses, and rumblestrip setup, which acts as the user. A
// command the hook can't read is refused, never left to run as the owner.
func TestOnlyTheAgentsCommandsChange(t *testing.T) {
	cases := []struct {
		what, input string
		check, code int
		says        string
	}{
		{"an edit", `{"tool_name":"Edit","tool_input":{"file_path":"/home/dev/app/a.go"}}`, 0, 0, ""},
		{"rumblestrip setup", bash("rumblestrip setup"), 0, 0, ""},
		{"a command the check refuses", bash("git push origin main"), 2, 2, ""},
		{"a command with no command", `{"tool_name":"Bash","tool_input":{}}`, 0, 2, "rumblestrip: the command can't be read"},
		{"an input that isn't JSON", "Bash", 0, 2, "rumblestrip: the hook's input can't be read"},
	}
	for _, c := range cases {
		r := newRig(t).pulled()
		r.docker.code = c.check
		got := r.run(t, c.input, "hook", "pre-tool")
		if got.code != c.code || !strings.HasPrefix(got.err, c.says) || updated(t, got.out) != nil {
			t.Errorf("%s ended %d %q, and Claude Code runs %v; want %d, %q, and nothing new", c.what, got.code, got.err, updated(t, got.out), c.code, c.says)
		}
	}
}

// WHY: the fake container says what it ran; the hook's answer, when it
// gives one, is the line after.
func updated(t *testing.T, out string) map[string]any {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(out), "\n")
	last := lines[len(lines)-1]
	if !strings.HasPrefix(last, "{") {
		return nil
	}
	var a map[string]any
	if err := json.Unmarshal([]byte(last), &a); err != nil {
		t.Fatalf("the hook answers %q: %v", last, err)
	}
	return a
}
