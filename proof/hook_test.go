package proof_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func bash(t *testing.T, dir, command string) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"tool_name": "Bash", "cwd": dir, "tool_input": map[string]string{"command": command}})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// WHY: the work leaves the machine checked, as the merge check will judge
// it: before a push, by git or gh stack, the hook runs rumblestrip check,
// and refuses the push with what fails; a change that passes goes through,
// and the hook says nothing.
func TestThePreToolHookChecksTheWorkBeforeItIsPushed(t *testing.T) {
	withZizmor(t)
	for _, c := range []struct {
		change trialCase
		line   string
		code   int
		want   string
	}{
		{caseNamed(t, "m5-only-tests"), "git push -u origin feat/x", 2, "Oldest is reached by tests only"},
		{trialCase{name: "no change"}, "gh stack submit --auto", 0, ""},
	} {
		dir := changeOf(t, c.change)
		gitIn(t, dir, "update-ref", "refs/remotes/origin/main", "base")
		out, code := hookRun(t, bash(t, dir, c.line), "pre-tool")
		if code != c.code || !strings.Contains(out, c.want) || c.code == 2 && !strings.Contains(out, "before you push") || c.code == 0 && out != "" {
			t.Errorf("%s on %s: exit %d\n%s", c.line, c.change.name, code, out)
		}
	}
}

// WHY: the plugin asks rumblestrip before each command the agent runs. A gesture
// past Rumblestrip is refused before it reaches the platform, and a commit
// waits until it holds no secret: one committed stays in the history,
// where only a rewrite removes it.
func TestThePreToolHookRefusesAGestureAndACommitWithAStagedSecret(t *testing.T) {
	dir := changeOf(t, trialCase{name: "no change"})
	if out, code := hookRun(t, bash(t, dir, "git -C . push origin main"), "pre-tool"); code != 2 || !strings.Contains(out, "through a pull request only") {
		t.Errorf("a push to main: exit %d\n%s", code, out)
	}
	if out, code := hookRun(t, bash(t, dir, "git commit -m notes"), "pre-tool"); code != 0 {
		t.Fatalf("a commit with nothing wrong staged: exit %d\n%s", code, out)
	}
	token := "ghp_" + strings.Repeat("a1B2c3D4e5F6", 3)
	if err := os.WriteFile(filepath.Join(dir, "settings.txt"), []byte("token = \""+token+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "settings.txt")
	if out, code := hookRun(t, bash(t, dir, "git add -A && git commit -m notes"), "pre-tool"); code != 2 || !strings.Contains(out, "settings.txt:1: github-pat") {
		t.Errorf("a commit with a staged token: exit %d\n%s", code, out)
	}
}

// WHY: the owner asks the agent to turn a gate off or on. Of what runs or
// configures the checks, the hook lets it edit the gates file alone, which
// the guard then holds for the owner.
func TestThePreToolHookLetsTheAgentEditTheGatesAndNoOtherHarnessFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o750); err != nil {
		t.Fatal(err)
	}
	for file, code := range map[string]int{
		".rumblestrip/gates.json":           0,
		".rumblestrip/reread.jsonl":         2,
		".rumblestrip/app.json":             2,
		".github/workflows/rumblestrip.yml": 2,
		".claude/settings.json":             2,
	} {
		data, err := json.Marshal(map[string]any{"tool_name": "Write", "cwd": dir, "tool_input": map[string]string{"file_path": filepath.Join(dir, filepath.FromSlash(file))}})
		if err != nil {
			t.Fatal(err)
		}
		if out, got := hookRun(t, string(data), "pre-tool"); got != code || code == 2 && !strings.Contains(out, "the owner's to change") {
			t.Errorf("an edit of %s: exit %d, want %d\n%s", file, got, code, out)
		}
	}
}
