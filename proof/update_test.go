package proof_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	rscheck "github.com/McReaper/rumblestrip-go/internal/check"
)

const checkWorkflow = "../.github/workflows/rumblestrip-check.yml"

func stepOutput(t *testing.T, script string, env ...string) (string, int) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "output")
	_, code, _ := runStep(t, script, append(env, "GITHUB_OUTPUT="+out)...)
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data)), code
}

// WHY: a bot's dependency update has no agent's work to judge, so only what
// shows the update works runs on it: the tests, which build the code, the
// spec and the dependencies.
func TestABotsDependencyUpdateRunsOnlyWhatShowsItWorks(t *testing.T) {
	author := stepRun(t, checkWorkflow, "Is it a bot's dependency update?")
	for login, want := range map[string]string{
		"dependabot[bot]": "update=true", "renovate[bot]": "update=true",
		"t7-companion-maintainer[bot]": "update=false", "octo": "update=false",
	} {
		if got, code := stepOutput(t, author, "AUTHOR="+login); code != 0 || got != want {
			t.Errorf("a pull request by %s: exit %d, %q, want %q", login, code, got, want)
		}
	}
	if got := plannedGates(t, "true", "go.mod", "go.sum"); !slices.Equal(got, []string{"dependencies", "go-test", "spec"}) {
		t.Errorf("a bot's update runs %v", got)
	}
}

// WHY: a spec's pull request changes features/ alone, so only the gates
// that judge the spec and its steps can fail it. A gate that can't fail
// gets no job, as on a bot's update.
func TestASpecsPullRequestRunsOnlyTheGatesThatJudgeTheSpec(t *testing.T) {
	spec := []string{"golangci-lint-linux", "rumblestrip-vet-linux", "golangci-lint-windows", "rumblestrip-vet-windows", "spec", "guard", "gitleaks", "title"}
	if got := plannedGates(t, "false", "features/notes.feature", "features/notes_test.go"); !slices.Equal(got, spec) {
		t.Errorf("a spec's pull request runs %v, want %v", got, spec)
	}
	for _, files := range [][]string{
		{"features/notes.feature", "internal/notes/notes.go"},
		// WHY: gh names a file renamed into features/ by its old path too.
		{"features/notes_test.go", "internal/notes/notes_test.go"},
		{},
	} {
		if got := plannedGates(t, "false", files...); len(got) != 21 {
			t.Errorf("a change to %v runs %d gates, want all 21: %v", files, len(got), got)
		}
	}
}

// WHY: the version job's step picks the gates from the pull request's
// files, which a fake gh gives here.
func plannedGates(t *testing.T, update string, files ...string) []string {
	t.Helper()
	gates := plannedGateJobs(t, update, files...)
	ids := make([]string, 0, len(gates))
	for _, g := range gates {
		ids = append(ids, g.ID)
	}
	return ids
}

func plannedGateJobs(t *testing.T, update string, files ...string) []rscheck.Gate {
	t.Helper()
	step := stepRun(t, checkWorkflow, "Which gates judge this change?")
	fake := `gh() { for f in $FILES; do echo "$f"; done; }
`
	got, code := stepOutput(t, fake+step, "UPDATE="+update, "FILES="+strings.Join(files, " "), "REPO=o/r", "PR=1")
	payload, ok := strings.CutPrefix(got, "gates=")
	if code != 0 || !ok {
		t.Fatalf("the gates step: exit %d, %q", code, got)
	}
	var planned []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	if err := json.Unmarshal([]byte(payload), &planned); err != nil {
		t.Fatalf("the gates step's output: %v: %s", err, payload)
	}
	gates := make([]rscheck.Gate, 0, len(planned))
	for _, g := range planned {
		gates = append(gates, rscheck.Gate{ID: g.ID, Title: g.Title})
	}
	return gates
}

// WHY: Rumblestrip posts no comment and no label on a bot's dependency
// update, yet what it changes of the owner's, a pin in .github/ say, still
// waits for their approval.
func TestABotsDependencyUpdateGetsNoCommentButStillWaitsForTheOwner(t *testing.T) {
	sheet := stepRun(t, checkWorkflow, "Post the review sheet and the owner's approval status")
	fake := `gh() {
  echo "gh $*" >> "$LOG"
  case "$*" in *comments*--jq*) echo "https://x/c" ;; esac
}
rumblestrip() {
  echo "rumblestrip $*" >> "$LOG"
  case "$*" in
  *--approval*) echo "$STATE" ;;
  *--labels*) echo "+human-review" ;;
  *) echo "the sheet" ;;
  esac
}
`
	for _, c := range []struct {
		update, state, status string
		comments              bool
	}{
		{"true", "none", "state=success", false},
		{"true", "waiting", "state=pending", false},
		{"false", "waiting", "state=pending", true},
	} {
		out := filepath.Join(t.TempDir(), "output")
		_, code, log := runStep(t, fake+sheet, "UPDATE="+c.update, "STATE="+c.state, "PR=7", "HEAD=abc", "BASE=main", "OWNER=octo", "APPROVED=false", "GITHUB_OUTPUT="+out)
		commented := strings.Contains(log, "rumblestrip comment") || strings.Contains(log, "label")
		if code != 0 || commented != c.comments || !strings.Contains(log, c.status) {
			t.Errorf("update %s, approval %s: exit %d, commented %v, want %v, and %s:\n%s", c.update, c.state, code, commented, c.comments, c.status, log)
		}
	}
}
