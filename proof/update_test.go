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
		"dependabot[bot]": "update=true", "renovate[bot]": "update=true", "rumblestrip-updates[bot]": "update=true",
		"t7-companion-maintainer[bot]": "update=false", "octo": "update=false",
	} {
		if got, code := stepOutput(t, author, "AUTHOR="+login, "UPDATES_BOT=rumblestrip-updates[bot]"); code != 0 || got != want {
			t.Errorf("a pull request by %s: exit %d, %q, want %q", login, code, got, want)
		}
	}
	if got, _ := stepOutput(t, author, "AUTHOR=rumblestrip-updates[bot]", "UPDATES_BOT="); got != "update=false" {
		t.Errorf("an App no caller names as its updates bot: %q", got)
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
	gates, _ := plannedWithOff(t, gatesStep{update: update, files: files})
	return gates
}

// WHY: what the gates step reads: whether a bot wrote the change, the files
// it touches, and the base's .rumblestrip/gates.json, if any.
type gatesStep struct {
	update  string
	files   []string
	offFile string
}

// WHY: the fake answers the files the change touches, and the base's
// .rumblestrip/gates.json, base64 as GitHub gives it, or a 404 without one.
const gatesStepFake = `gh() {
  case "$*" in
  *contents/.rumblestrip/gates.json*)
    if [ -z "$OFF_FILE" ]; then echo 'gh: Not Found (HTTP 404)' >&2; return 1; fi
    printf '%s' "$OFF_FILE" | base64 ;;
  *) for f in $FILES; do echo "$f"; done ;;
  esac
}
`

func plannedWithOff(t *testing.T, g gatesStep) ([]rscheck.Gate, string) {
	t.Helper()
	step := stepRun(t, checkWorkflow, "Which gates judge this change?")
	got, code := stepOutput(t, gatesStepFake+step, "UPDATE="+g.update, "FILES="+strings.Join(g.files, " "), "REPO=o/r", "PR=1", "BASE_SHA=b1", "OFF_FILE="+g.offFile, "RUNNER_TEMP="+t.TempDir())
	lines := strings.Split(got, "\n")
	payload, ok := strings.CutPrefix(lines[0], "gates=")
	if code != 0 || !ok || len(lines) != 2 {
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
	return gates, strings.TrimPrefix(lines[1], "off=")
}

// WHY: the owner may turn a gate off, in a file only they can change; as
// the base has it, so a change can't turn off the gate that would fail it.
// The run's summary says which, and why, so off never passes for green.
func TestAGateTheOwnerTurnedOffGetsNoJob(t *testing.T) {
	gates, off := plannedWithOff(t, gatesStep{update: "false", files: []string{"internal/x.go"}, offFile: `{"off": {"go-arch-lint": "Rumblestrip is laid out by command"}}`})
	for _, g := range gates {
		if g.ID == "go-arch-lint" {
			t.Errorf("a gate the owner turned off has a job: %v", gates)
		}
	}
	if want := `[{"title":"Architecture","why":"Rumblestrip is laid out by command"}]`; off != want || len(gates) != 20 {
		t.Errorf("%d gates, off %s; want 20 and %s", len(gates), off, want)
	}
}

// WHY: a failed read of the base's file is no file: the step stops rather
// than run with no gate off, or with whatever GitHub printed.
func TestTheGatesStepStopsWhenGitHubFailsToGiveTheOffFile(t *testing.T) {
	step := stepRun(t, checkWorkflow, "Which gates judge this change?")
	fake := `gh() {
  case "$*" in
  *contents/*) echo 'gh: No server is currently available (HTTP 503)' >&2; return 1 ;;
  *) echo internal/x.go ;;
  esac
}
`
	out := filepath.Join(t.TempDir(), "output")
	_, code, _ := runStep(t, fake+step, "UPDATE=false", "REPO=o/r", "PR=1", "BASE_SHA=b1", "RUNNER_TEMP="+t.TempDir(), "GITHUB_OUTPUT="+out)
	if _, err := os.Stat(out); code == 0 || err == nil {
		t.Errorf("exit %d, output written %v; want the step to stop before any output", code, err == nil)
	}
}

// WHY: a bot's dependency update gets Rumblestrip's comment and labels
// only when something of the owner's waits, or waited, so the owner reads
// what they approve: a pin in .github/, a new power. One that changes
// nothing of theirs merges without a word.
func TestABotsDependencyUpdateGetsACommentOnlyWhenSomethingWaitsForTheOwner(t *testing.T) {
	sheet := stepRun(t, checkWorkflow, "Post the review sheet and the owner's approval status")
	fake := `gh() {
  echo "gh $*" >> "$LOG"
  case "$*" in *issues/7/comments*) [ -z "$COMMENTED" ] || echo 42 ;; esac
}
rumblestrip() {
  echo "rumblestrip $*" >> "$LOG"
  case "$*" in
  *--approval*) echo "$STATE" ;;
  *--labels*) echo "+human-review" ;;
  *comment*) echo "https://x/c" ;;
  *) echo "the sheet" ;;
  esac
}
`
	for _, c := range []struct {
		update, state, before, status string
		comments                      bool
	}{
		{"true", "none", "", "state=success", false},
		{"true", "none", "yes", "state=success", true},
		{"true", "waiting", "", "state=pending", true},
		{"true", "approved", "yes", "state=success", true},
		{"false", "waiting", "", "state=pending", true},
	} {
		out := filepath.Join(t.TempDir(), "output")
		_, code, log := runStep(t, fake+sheet, "UPDATE="+c.update, "STATE="+c.state, "COMMENTED="+c.before, "REPO=o/r", "PR=7", "HEAD=abc", "BASE=main", "OWNER=octo", "APPROVED=false", "GITHUB_OUTPUT="+out)
		commented := strings.Contains(log, "rumblestrip comment")
		if code != 0 || commented != c.comments || !strings.Contains(log, c.status) {
			t.Errorf("update %s, approval %s, commented before %q: exit %d, commented %v, want %v, and %s:\n%s", c.update, c.state, c.before, code, commented, c.comments, c.status, log)
		}
	}
}
