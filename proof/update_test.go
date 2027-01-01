package proof_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	rscheck "github.com/McReaper/rumblestrip-go/internal/check"
)

const checkWorkflow = "../.github/workflows/rumblestrip-check.yml"

// WHY: a bot's pull request runs every gate but the title's, which the
// bot writes, often past 72 letters. It is marked as the bot's, so its
// sheet stays quiet while nothing waits for the owner. Dependabot,
// Renovate and the caller's updates bot are bots; another App isn't.
func TestABotsPullRequestRunsEveryGateButTheTitles(t *testing.T) {
	parallel(t)
	pr := botPR{files: []string{"go.mod", "go.sum"}}
	for login, want := range map[string]string{
		dependabot: "true", "renovate[bot]": "true", "rumblestrip-updates[bot]": "true",
		"t7-companion-maintainer[bot]": "false", "octo": "false",
	} {
		pr.author, pr.updatesBot = login, "rumblestrip-updates[bot]"
		gates := map[string]int{"true": 18, "false": 19}[want]
		if p := pr.plan(t); p.update != want || len(p.gates) != gates {
			t.Errorf("a pull request by %s: update=%s, %d gates, want update=%s and %d", login, p.update, len(p.gates), want, gates)
		}
	}
	pr.author, pr.updatesBot = "rumblestrip-updates[bot]", ""
	if p := pr.plan(t); p.update != "false" {
		t.Errorf("an App no caller names as its updates bot: update=%s", p.update)
	}
}

const dependabot = "dependabot[bot]"

// WHY: a pull request: who opened it and the files it changes, a name
// "a->b" renaming a to b; the caller's updates bot; and the base's
// .rumblestrip/gates.json, if any.
type botPR struct {
	author, updatesBot string
	files              []string
	offFile            string
}

// WHY: the step's docker runs the rumblestrip built here, as the image
// would, in the workspace it mounts.
const dockerFake = `docker() {
  echo "docker $*" >> "$LOG"
  while [ "$1" != "$IMAGE" ]; do shift; done
  shift 2
  "$RUMBLESTRIP" "$@"
}
`

// WHY: the pull request as the first job checks it out, at its head: the
// base's files, then the change's on top. It returns the checkout and the
// base's commit.
func (pr botPR) checkout(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	files := map[string]string{"README.md": "notes\n"}
	if pr.offFile != "" {
		files[".rumblestrip/gates.json"] = pr.offFile
	}
	for _, n := range pr.files {
		from, _, _ := strings.Cut(n, "->")
		files[from] = "package x // " + from + "\n"
	}
	writeFiles(t, dir, files)
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "base")
	base := strings.TrimSpace(gitOutput(t, dir, "rev-parse", "HEAD"))
	for _, n := range pr.files {
		if from, to, renamed := strings.Cut(n, "->"); renamed {
			writeFiles(t, dir, map[string]string{to: ""})
			gitIn(t, dir, "mv", "-f", from, to)
		} else {
			writeFiles(t, dir, map[string]string{n: "package x // " + n + ", changed\n"})
		}
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "the change")
	return dir, base
}

// WHY: what the gates step gives GitHub, whether the change is a bot's
// update, its gates, those turned off and whether it changes the CI, and
// the calls the step made.
type gatesPlan struct {
	update, off, ci, log string
	gates                []rscheck.Gate
}

// WHY: the version job's step picks the gates of the pull request, checked
// out here, with the rumblestrip its image would run.
func (pr botPR) plan(t *testing.T) gatesPlan {
	t.Helper()
	dir, base := pr.checkout(t)
	out := filepath.Join(t.TempDir(), "output")
	step := stepRun(t, checkWorkflow, "Which gates judge this change?").in(dir)
	stdout, code, log := runStep(t, step.with(dockerFake, fakeGitHub(t)), "AUTHOR="+pr.author, "UPDATES_BOT="+pr.updatesBot,
		"BASE_SHA="+base, "IMAGE=ghcr.io/mcreaper/rumblestrip:sha-abc", "RUMBLESTRIP="+built(t), "GITHUB_OUTPUT="+out)
	if want := " --workdir /work ghcr.io/mcreaper/rumblestrip:sha-abc rumblestrip ci gates --author " + pr.author + " "; code != 0 || !strings.Contains(log, want) {
		t.Fatalf("the gates step: exit %d, want it to run %q\n%s\n%s", code, want, stdout, log)
	}
	p := gatesPlan{log: log}
	var payload string
	for line := range strings.Lines(readFile(t, out)) {
		name, value, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "=")
		switch name {
		case "update":
			p.update = value
		case "gates":
			payload = value
		case "off":
			p.off = value
		case "ci":
			p.ci = value
		}
	}
	var planned []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	decodeJSON(t, payload, &planned)
	for _, g := range planned {
		p.gates = append(p.gates, rscheck.Gate{ID: g.ID, Title: g.Title})
	}
	return p
}

// WHY: a spec's pull request changes features/ alone, so only the gates
// that judge the spec and its steps can fail it. A gate that can't fail
// gets no job.
func TestASpecsPullRequestRunsOnlyTheGatesThatJudgeTheSpec(t *testing.T) {
	parallel(t)
	spec := []string{"golangci-lint", "rumblestrip-vet", "spec", "guard", "gitleaks", "title"}
	if got := plannedGates(t, "false", "features/notes.feature", "features/notes_test.go"); !slices.Equal(got, spec) {
		t.Errorf("a spec's pull request runs %v, want %v", got, spec)
	}
	for _, files := range [][]string{
		{"features/notes.feature", "internal/notes/notes.go"},
		// WHY: git names a file renamed into features/ by its old path too.
		{"internal/notes/notes_test.go->features/notes_test.go"},
		{},
	} {
		if p := (botPR{author: "octo", files: files}).plan(t); len(p.gates) != 19 {
			t.Errorf("a change to %v runs %d gates, want all 19: %v", files, len(p.gates), p.gates)
		}
	}
}

func plannedGates(t *testing.T, update string, files ...string) []string {
	t.Helper()
	gates := plannedGateJobs(t, update, files...)
	ids := make([]string, 0, len(gates))
	for _, g := range gates {
		ids = append(ids, g.ID)
	}
	return ids
}

// WHY: the gates of a change to the files named: one by the agent, or
// with update true, Dependabot's.
func plannedGateJobs(t *testing.T, update string, names ...string) []rscheck.Gate {
	t.Helper()
	pr := botPR{author: "octo", files: names}
	if update == "true" {
		pr.author = dependabot
	}
	p := pr.plan(t)
	if p.update != update {
		t.Fatalf("a change to %v: update=%s, want %s", names, p.update, update)
	}
	return p.gates
}

// WHY: the owner may turn a gate off, in a file only they can change; as
// the base has it, so a change can't turn off the gate that would fail it.
// The run's summary says which, and why, so off never passes for green.
func TestAGateTheOwnerTurnedOffGetsNoJob(t *testing.T) {
	parallel(t)
	p := botPR{author: "octo", files: []string{"internal/x.go"}, offFile: `{"off": {"go-arch-lint": "Rumblestrip is laid out by command"}}`}.plan(t)
	for _, g := range p.gates {
		if g.ID == "go-arch-lint" {
			t.Errorf("a gate the owner turned off has a job: %v", p.gates)
		}
	}
	if want := `[{"title":"Architecture","why":"Rumblestrip is laid out by command"}]`; p.off != want || len(p.gates) != 18 {
		t.Errorf("%d gates, off %s; want 18 and %s", len(p.gates), p.off, want)
	}
}

// WHY: a change to the workflows, Rumblestrip's pin say, is the owner's to
// merge, as Rumblestrip's App may not change the CI, by a renamed file's
// old path too.
func TestTheGatesStepSaysWhenAChangeTouchesTheWorkflows(t *testing.T) {
	parallel(t)
	for name, c := range map[string]struct {
		files []string
		ci    string
	}{
		"a Go file":            {[]string{"internal/notes/notes.go"}, "false"},
		"Rumblestrip's pin":    {[]string{".github/workflows/rumblestrip.yml"}, "true"},
		"a workflow moved out": {[]string{".github/workflows/ci.yml->ci/ci.yml"}, "true"},
	} {
		if p := (botPR{author: "octo", files: c.files}).plan(t); p.ci != c.ci {
			t.Errorf("%s: ci=%s, want %s", name, p.ci, c.ci)
		}
	}
}

// WHY: a base git can't find stops the step rather than plan on nothing.
func TestTheGatesStepStopsWhenGitCantReadTheBase(t *testing.T) {
	parallel(t)
	dir, _ := (botPR{author: "octo", files: []string{"internal/x.go"}}).checkout(t)
	out := filepath.Join(t.TempDir(), "output")
	stdout, code, _ := runStep(t, stepRun(t, checkWorkflow, "Which gates judge this change?").in(dir).with(dockerFake, fakeGitHub(t)),
		"AUTHOR=octo", "BASE_SHA="+strings.Repeat("ab", 20), "IMAGE=img", "RUMBLESTRIP="+built(t), "GITHUB_OUTPUT="+out)
	if _, err := os.Stat(out); code == 0 || err == nil {
		t.Errorf("exit %d, output written %v; want the step to stop before any output:\n%s", code, err == nil, stdout)
	}
}

// WHY: a bot's dependency update gets Rumblestrip's comment and labels
// only when something of the owner's waits, or waited, so the owner reads
// what they approve: a pin in .github/, a new power. One that changes
// nothing of theirs merges without a word. The step runs the rumblestrip
// built here on a change whose review is as the case says, and posts the
// owner's approval status the ruleset requires, pending while they have
// something to approve.
func TestABotsDependencyUpdateGetsACommentOnlyWhenSomethingWaitsForTheOwner(t *testing.T) {
	parallel(t)
	none, theirs := sheetApp(t, trialCase{name: "no change"}), sheetApp(t, caseNamed(t, "t2-review-sheet"))
	for _, c := range []struct {
		app, update, approved, before, status string
		comments                              bool
	}{
		{none, "true", "false", "", "success", false},
		{none, "true", "false", "yes", "success", true},
		{theirs, "true", "false", "", "pending", true},
		{theirs, "true", "true", "yes", "success", true},
		{none, "false", "false", "", "success", true},
	} {
		comments := []map[string]any{{"id": 41, "user": map[string]string{"login": "octo"}, "body": "Looks right to me."}}
		if c.before != "" {
			comments = append(comments, map[string]any{"id": 42, "user": map[string]string{"login": "github-actions[bot]"}, "body": "<!-- rumblestrip -->\n<!-- rumblestrip status -->\n✅ Every check passes."})
		}
		gh := fakeGitHub(t,
			route{"GET repos/o/r/issues/7/comments?*", []string{jsonOf(t, comments)}},
			route{"POST repos/o/r/issues/7/comments", []string{`{"id": 43, "html_url": "https://x/c43"}`}},
			route{"PATCH repos/o/r/issues/comments/42", []string{`{"id": 42, "html_url": "https://x/c42"}`}},
			route{"POST repos/o/r/labels", []string{`{"name": "human-review"}`}},
			route{"POST repos/o/r/issues/7/labels", []string{`[{"name": "human-review"}]`}},
			route{"DELETE repos/o/r/issues/7/labels/human-review", []string{httpError(404, "Label does not exist")}},
			route{"POST repos/o/r/statuses/abc", []string{`{"state": "success", "context": "Rumblestrip / Owner approval"}`}},
		)
		out := filepath.Join(t.TempDir(), "output")
		stdout, code, log := runStep(t, stepRun(t, checkWorkflow, "Post the review sheet and the owner's approval status").with(sheetFake, gh),
			"APP="+c.app, "RUMBLESTRIP="+built(t), "UPDATE="+c.update, "PR=7", "HEAD=abc", "BASE=main", "OWNER=octo", "APPROVED="+c.approved, "GITHUB_OUTPUT="+out)
		commented := strings.Contains(log, " repos/o/r/issues/7/comments ") || strings.Contains(log, " repos/o/r/issues/comments/42 ")
		if status := gh.field(t, "state"); code != 0 || commented != c.comments || status != c.status || gh.field(t, "context") != approvalStatus || !strings.HasPrefix(readFile(t, out), "approval=") {
			t.Errorf("%s, update %s, approved %s, commented before %q: exit %d, commented %v, want %v; status %s, want %s:\n%s\n%s", filepath.Base(c.app), c.update, c.approved, c.before, code, commented, c.comments, status, c.status, stdout, log)
		}
	}
}

// WHY: the review sheet's job runs rumblestrip in the checkout of the
// pull request: here, the app at $APP.
const sheetFake = `rumblestrip() { (cd "$APP" && "$RUMBLESTRIP" "$@"); }
`

// WHY: the checkout of a pull request that makes c's change, whose base is
// origin/main, as actions/checkout leaves it.
func sheetApp(t *testing.T, c trialCase) string {
	t.Helper()
	dir := changeOf(t, c)
	gitIn(t, dir, "update-ref", "refs/remotes/origin/main", "base")
	return dir
}
