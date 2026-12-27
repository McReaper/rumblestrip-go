package proof_test

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// WHY: a pull request in a GitHub stack has the branch below as its base,
// and github.base_ref names the stack's base, main: a guard judging against
// it counted the whole stack below (#253: 789 lines, not its own 394).
// Every workflow reads the pull request's own base.
func TestEveryWorkflowJudgesAPullRequestAgainstItsOwnBase(t *testing.T) {
	parallel(t)
	files, err := filepath.Glob("../.github/workflows/*.yml")
	if err != nil || len(files) == 0 {
		t.Fatalf("the workflows: %v", err)
	}
	for _, f := range files {
		if strings.Contains(readFile(t, f), "github.base_ref") {
			t.Errorf("%s reads github.base_ref, the stack's base: read github.event.pull_request.base.ref", f)
		}
	}
	for _, step := range []string{"List what the change loosens, for the owner", "Judge Rumblestrip with the change's own Rumblestrip"} {
		if got, want := stepRun(t, ciWorkflow, step).env["BASE"], "${{ github.event.pull_request.base.ref }}"; got != want {
			t.Errorf("ci.yml's step %q takes BASE from %s, want %s", step, got, want)
		}
	}
}

// WHY: GitHub moves ubuntu-latest to a new Ubuntu when it decides, and a
// job breaks with nothing changed here. Every job names its runner's
// version, which Rumblestrip moves on purpose.
func TestEveryJobPinsItsRunner(t *testing.T) {
	parallel(t)
	files, err := filepath.Glob("../.github/workflows/*.yml")
	if err != nil || len(files) == 0 {
		t.Fatalf("the workflows: %v", err)
	}
	for _, f := range files {
		for _, m := range runsOn.FindAllStringSubmatch(readFile(t, f), -1) {
			if strings.HasSuffix(m[1], "-latest") {
				t.Errorf("%s runs a job on %s: name its version, as ubuntu-24.04", f, m[1])
			}
		}
	}
}

var runsOn = regexp.MustCompile(`(?m)^ +runs-on: *(\S+)`)

func jobs(t *testing.T, path string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_, body, ok := strings.Cut(string(data), "\njobs:\n")
	if !ok {
		t.Fatalf("%s has no jobs", path)
	}
	job := regexp.MustCompile(`^  ([a-z][a-z0-9_-]*):\s*$`)
	out := map[string]string{}
	id := ""
	for line := range strings.Lines(body) {
		if m := job.FindStringSubmatch(strings.TrimRight(line, "\n")); m != nil {
			id = m[1]
			out[id] = ""
		} else if id != "" {
			out[id] += line
		}
	}
	return out
}

// WHY: the merge check runs on pull requests only, so every check it
// reports counts for the ruleset; the owner's approval re-runs the review
// sheet's job of that run, from a workflow of its own, whose jobs never
// show as skipped on the pull request.
func TestTheOwnersApprovalReRunsTheMergeCheckFromAWorkflowOfItsOwn(t *testing.T) {
	parallel(t)
	for path, want := range map[string][]string{
		"../internal/initrepo/files/rumblestrip.yml":          {"/rumblestrip-check.yml@", "    name: Pull request\n"},
		"../internal/initrepo/files/rumblestrip-approval.yml": {"/rumblestrip-approval.yml@", "actions: write", "statuses: read"},
	} {
		js := jobs(t, path)
		if len(js) != 1 {
			t.Errorf("%s has jobs %v, want one", path, slices.Sorted(maps.Keys(js)))
		}
		for _, body := range js {
			for _, w := range want {
				if !strings.Contains(body, w) {
					t.Errorf("%s's job lacks %q:\n%s", path, w, body)
				}
			}
		}
	}
	for path, trigger := range map[string]string{"../internal/initrepo/files/rumblestrip.yml": "\n  pull_request:\n", "../internal/initrepo/files/rumblestrip-approval.yml": "\n  pull_request_review:\n"} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		on, _, _ := strings.Cut(string(data), "\njobs:\n")
		if strings.Count(on, "\n  pull_request") != 1 || !strings.Contains(on, trigger) {
			t.Errorf("%s runs on more or other than%s", path, trigger)
		}
	}
}

// WHY: GitHub counts a skipped check as passed. An edit of the description
// alone runs nothing at all, by the caller's condition, rather than a run
// whose Check skips; and Check runs whatever the jobs before it did, so it
// fails rather than skips.
func TestTheRequiredCheckNeverSkips(t *testing.T) {
	parallel(t)
	pr := jobs(t, "../internal/initrepo/files/rumblestrip.yml")["pr"]
	if !strings.Contains(pr, "    if: github.event.action != 'edited' || github.event.changes.title || github.event.changes.base\n") {
		t.Errorf("rumblestrip.yml's job runs on every edit:\n%s", pr)
	}
	called := jobs(t, "../.github/workflows/rumblestrip-check.yml")
	if !strings.Contains(called["check"], "    if: ${{ !cancelled() }}\n") {
		t.Errorf("Check skips when a job before it failed:\n%s", called["check"])
	}
	for id, body := range called {
		if id != "check" && id != "merge" && strings.Contains(body, "\n    if:") {
			t.Errorf("rumblestrip-check.yml's %s job has a condition: a job it skips makes Check pass", id)
		}
	}
}

// WHY: the owner's approval status is required, and only a job that runs
// none of the change's code may post it: code under test could read the
// job's token. The review sheet's job alone writes statuses, through
// rumblestrip review --post, whose status the sheet's proof reads, and
// takes the MCP tools from the job that runs the programs with a read-only
// token.
func TestOnlyTheReviewSheetsJobPostsTheOwnersApproval(t *testing.T) {
	parallel(t)
	all := jobs(t, "../.github/workflows/rumblestrip-check.yml")
	for id, body := range all {
		writes := strings.Contains(body, "statuses: write")
		if writes != (id == "review") {
			t.Errorf("job %s writes statuses: %v", id, writes)
		}
	}
	review := all["review"]
	if !strings.Contains(review, "approval=$(rumblestrip review ") || !strings.Contains(review, " --post ") || strings.Contains(review, "go test") || strings.Contains(review, "rumblestrip check") ||
		!strings.Contains(review, `--tools "$RUNNER_TEMP/tools/tools.json" --post`) {
		t.Errorf("the review sheet's job doesn't post the owner's approval with rumblestrip review --post, runs the change's code, or reads the tools from no list:\n%s", review)
	}
	if tools := all["tools"]; !strings.Contains(tools, "    permissions:\n      contents: read\n    steps:") || !strings.Contains(tools, "--list-tools") {
		t.Errorf("the MCP tools job lists no tools, or with more than a read-only token:\n%s", tools)
	}
}
