package proof_test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	rscheck "github.com/McReaper/rumblestrip-go/internal/check"
)

const checkWorkflow = "../.github/workflows/rumblestrip-check.yml"

// WHY: a bot's dependency update has no agent's work to judge, so only what
// shows the update works runs on it: the tests, which build the code, the
// spec, the dependencies, and Rumblestrip's files, which a move of
// Rumblestrip's pin leaves out of step if Renovate misses one. Rumblestrip
// asks GitHub for the commits of a bot's pull request only.
func TestABotsDependencyUpdateRunsOnlyWhatShowsItWorks(t *testing.T) {
	update := botPR{files: []map[string]string{changed("go.mod", ""), changed("go.sum", "")}}
	for login, want := range map[string]string{
		dependabot: "true", "renovate[bot]": "true", "rumblestrip-updates[bot]": "true",
		"t7-companion-maintainer[bot]": "false", "octo": "false",
	} {
		update.author, update.updatesBot = login, "rumblestrip-updates[bot]"
		update.commits = []map[string]any{commitBy(login, "web-flow")}
		p := update.plan(t)
		if asked := strings.Contains(p.log, "/commits?"); p.update != want || asked != (want == "true") {
			t.Errorf("a pull request by %s: update=%s, asked GitHub for its commits %v, want update=%s", login, p.update, asked, want)
		}
	}
	update.author, update.updatesBot = "rumblestrip-updates[bot]", ""
	if p := update.plan(t); p.update != "false" {
		t.Errorf("an App no caller names as its updates bot: update=%s", p.update)
	}
	if got := plannedGates(t, "true", "go.mod", "go.sum"); !slices.Equal(got, []string{"dependencies", "go-test", "spec", "rumblestrip-files"}) {
		t.Errorf("a bot's update runs %v", got)
	}
}

// WHY: the App the agent acts as may push onto a bot's branch. Only the
// bot's own signed commits, changing go.mod, go.sum or a pin's ref, take
// the short path: anything else runs every gate, as an agent's change does.
func TestABotsBranchCarryingMoreThanTheUpdateRunsEveryGate(t *testing.T) {
	bots := []map[string]any{commitBy(dependabot, "web-flow")}
	mod := []map[string]string{changed("go.mod", ""), changed("template/go.sum", "")}
	pin := "@@ -3,3 +3,3 @@ jobs:\n   pr:\n-    uses: McReaper/rumblestrip-go/.github/workflows/rumblestrip-check.yml@aaaa # v0.3.0\n+    uses: McReaper/rumblestrip-go/.github/workflows/rumblestrip-check.yml@bbbb # v0.4.0\n"
	settingsPin := "@@ -4,2 +4,2 @@\n" + `     "rumblestrip-go": {` + "\n-" + `      "source": { "source": "github", "repo": "McReaper/rumblestrip-go", "ref": "` + strings.Repeat("a", 40) + `" },` + "\n+" + `      "source": { "source": "github", "repo": "McReaper/rumblestrip-go", "ref": "` + strings.Repeat("b", 40) + `" },` + "\n"
	for _, c := range []struct {
		name  string
		pr    botPR
		gates int
	}{
		{"go.mod and go.sum", botPR{commits: bots, files: mod}, 4},
		{"Rumblestrip's pin", botPR{commits: bots, files: []map[string]string{changed(".github/workflows/rumblestrip.yml", pin)}}, 4},
		{"Rumblestrip's pin, in the workflows and the settings", botPR{commits: bots, files: []map[string]string{changed(".github/workflows/rumblestrip.yml", pin), changed(".claude/settings.json", settingsPin)}}, 4},
		{"a Go file", botPR{commits: bots, files: append(mod, changed("internal/notes/notes.go", ""))}, 21},
		{"a workflow's change beyond a pin", botPR{commits: bots, files: []map[string]string{changed(".github/workflows/rumblestrip.yml", pin+"+    secrets: inherit\n")}}, 21},
		{"a commit by the agent's App", botPR{commits: append(bots, commitBy("rumblestrip-agent[bot]", "rumblestrip-agent[bot]")), files: mod}, 21},
		{"a commit in the bot's name, unsigned", botPR{commits: []map[string]any{unsignedBy(dependabot)}, files: mod}, 21},
		{"a branch the bot's alone again since the run's commit", botPR{head: "c2", commits: bots, files: mod}, 21},
	} {
		c.pr.author = dependabot
		if p := c.pr.plan(t); len(p.gates) != c.gates {
			t.Errorf("a bot's branch with %s: update=%s, %d gates, want %d: %v", c.name, p.update, len(p.gates), c.gates, p.gates)
		}
	}
}

const dependabot = "dependabot[bot]"

// WHY: a pull request as GitHub lists it: who opened it, its commits and
// the files it changes, with their diffs; the caller's updates bot; the
// commit the run judges, c1 unless named; and the base's
// .rumblestrip/gates.json, if any.
type botPR struct {
	author, updatesBot, head string
	commits                  []map[string]any
	files                    []map[string]string
	offFile                  string
}

func commitBy(author, committer string) map[string]any {
	return map[string]any{
		"sha": "c1", "author": map[string]string{"login": author}, "committer": map[string]string{"login": committer},
		"commit": map[string]any{"verification": map[string]bool{"verified": true}},
	}
}

func unsignedBy(login string) map[string]any {
	c := commitBy(login, login)
	c["commit"] = map[string]any{"verification": map[string]bool{"verified": false}}
	return c
}

func changed(name, patch string) map[string]string {
	return map[string]string{"filename": name, "status": "modified", "patch": patch}
}

func renamed(from, to string) map[string]string {
	return map[string]string{"filename": to, "previous_filename": from, "status": "renamed"}
}

// WHY: the step's docker runs the rumblestrip built here, as the image
// would.
const dockerFake = `docker() {
  echo "docker $*" >> "$LOG"
  while [ "$1" != "$IMAGE" ]; do shift; done
  shift 2
  "$RUMBLESTRIP" "$@"
}
`

// WHY: GitHub answers the files the change touches, its commits, and the
// base's .rumblestrip/gates.json as its contents API gives a file, base64
// in lines of 60 characters, or a 404 without one.
func (pr botPR) github(t *testing.T) github {
	t.Helper()
	off := httpError(404, "Not Found")
	if pr.offFile != "" {
		content := base64.StdEncoding.EncodeToString([]byte(pr.offFile))
		var lines strings.Builder
		for ; len(content) > 60; content = content[60:] {
			lines.WriteString(content[:60] + "\n")
		}
		lines.WriteString(content + "\n")
		off = jsonOf(t, map[string]string{"name": "gates.json", "path": ".rumblestrip/gates.json", "type": "file", "encoding": "base64", "content": lines.String()})
	}
	return fakeGitHub(t,
		route{"GET repos/o/r/pulls/1/commits?*", []string{jsonOf(t, pr.commits)}},
		route{"GET repos/o/r/pulls/1/files?*", []string{jsonOf(t, pr.files)}},
		route{"GET repos/o/r/contents/.rumblestrip/gates.json?ref=b1", []string{off}},
	)
}

// WHY: what the gates step gives GitHub, whether the change is a bot's
// update, its gates, those turned off and whether it changes the CI, and
// the calls the step made.
type gatesPlan struct {
	update, off, ci, log string
	gates                []rscheck.Gate
}

// WHY: the version job's step picks the gates of the pull request, as
// GitHub gives it here, with the rumblestrip its image would run.
func (pr botPR) plan(t *testing.T) gatesPlan {
	t.Helper()
	if pr.head == "" {
		pr.head = "c1"
	}
	out := filepath.Join(t.TempDir(), "output")
	step := stepRun(t, checkWorkflow, "Which gates judge this change?")
	stdout, code, log := runStep(t, step.with(dockerFake, pr.github(t)), "AUTHOR="+pr.author, "UPDATES_BOT="+pr.updatesBot, "PR=1", "HEAD_SHA="+pr.head,
		"BASE_SHA=b1", "IMAGE=ghcr.io/mcreaper/rumblestrip:sha-abc", "RUMBLESTRIP="+built(t, "rumblestrip"), "GITHUB_OUTPUT="+out)
	if want := "docker run --rm --env GH_TOKEN ghcr.io/mcreaper/rumblestrip:sha-abc rumblestrip ci gates --repo o/r --pr 1 --author " + pr.author + " "; code != 0 || !strings.Contains(log, want) {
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
	if err := json.Unmarshal([]byte(payload), &planned); err != nil {
		t.Fatalf("the gates step's output: %v: %s", err, payload)
	}
	for _, g := range planned {
		p.gates = append(p.gates, rscheck.Gate{ID: g.ID, Title: g.Title})
	}
	return p
}

// WHY: a spec's pull request changes features/ alone, so only the gates
// that judge the spec and its steps can fail it. A gate that can't fail
// gets no job, as on a bot's update.
func TestASpecsPullRequestRunsOnlyTheGatesThatJudgeTheSpec(t *testing.T) {
	spec := []string{"golangci-lint-linux", "rumblestrip-vet-linux", "golangci-lint-windows", "rumblestrip-vet-windows", "spec", "guard", "gitleaks", "title"}
	if got := plannedGates(t, "false", "features/notes.feature", "features/notes_test.go"); !slices.Equal(got, spec) {
		t.Errorf("a spec's pull request runs %v, want %v", got, spec)
	}
	for _, files := range [][]map[string]string{
		{changed("features/notes.feature", ""), changed("internal/notes/notes.go", "")},
		// WHY: GitHub names a file renamed into features/ by its old path too.
		{renamed("internal/notes/notes_test.go", "features/notes_test.go")},
		{},
	} {
		if p := (botPR{author: "octo", files: files}).plan(t); len(p.gates) != 21 {
			t.Errorf("a change to %v runs %d gates, want all 21: %v", files, len(p.gates), p.gates)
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
// with update true, Dependabot's update.
func plannedGateJobs(t *testing.T, update string, names ...string) []rscheck.Gate {
	t.Helper()
	pr := botPR{author: "octo", files: []map[string]string{}}
	for _, name := range names {
		pr.files = append(pr.files, changed(name, ""))
	}
	if update == "true" {
		pr.author, pr.commits = dependabot, []map[string]any{commitBy(dependabot, "web-flow")}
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
	p := botPR{author: "octo", files: []map[string]string{changed("internal/x.go", "")}, offFile: `{"off": {"go-arch-lint": "Rumblestrip is laid out by command"}}`}.plan(t)
	for _, g := range p.gates {
		if g.ID == "go-arch-lint" {
			t.Errorf("a gate the owner turned off has a job: %v", p.gates)
		}
	}
	if want := `[{"title":"Architecture","why":"Rumblestrip is laid out by command"}]`; p.off != want || len(p.gates) != 20 {
		t.Errorf("%d gates, off %s; want 20 and %s", len(p.gates), p.off, want)
	}
}

// WHY: a change to the workflows, Rumblestrip's pin say, is the owner's to
// merge, as Rumblestrip's App may not change the CI: on any page of the
// files GitHub lists, and by a renamed file's old path too.
func TestTheGatesStepSaysWhenAChangeTouchesTheWorkflows(t *testing.T) {
	many := make([]map[string]string, 0, 100)
	for i := range 100 {
		many = append(many, changed(fmt.Sprintf("internal/notes/n%d.go", i), ""))
	}
	for name, c := range map[string]struct {
		pages [][]map[string]string
		ci    string
	}{
		"a Go file":                     {[][]map[string]string{{changed("internal/notes/notes.go", "")}}, "false"},
		"Rumblestrip's pin":             {[][]map[string]string{{changed(".github/workflows/rumblestrip.yml", "")}}, "true"},
		"a workflow moved out":          {[][]map[string]string{{renamed(".github/workflows/ci.yml", "ci/ci.yml")}}, "true"},
		"a workflow on the second page": {[][]map[string]string{many, {changed(".github/workflows/rumblestrip.yml", "")}}, "true"},
	} {
		pages := make([]string, 0, len(c.pages))
		for _, p := range c.pages {
			pages = append(pages, jsonOf(t, p))
		}
		gh := fakeGitHub(t,
			route{"GET repos/o/r/pulls/1/files?*", pages},
			route{"GET repos/o/r/contents/.rumblestrip/gates.json?ref=b1", []string{httpError(404, "Not Found")}},
		)
		out := filepath.Join(t.TempDir(), "output")
		stdout, code, _ := runStep(t, stepRun(t, checkWorkflow, "Which gates judge this change?").with(dockerFake, gh), "AUTHOR=octo", "PR=1", "HEAD_SHA=c1", "BASE_SHA=b1",
			"IMAGE=img", "RUMBLESTRIP="+built(t, "rumblestrip"), "GITHUB_OUTPUT="+out)
		if code != 0 || !strings.Contains(readFile(t, out), "\nci="+c.ci+"\n") {
			t.Errorf("%s: exit %d, want ci=%s:\n%s\n%s", name, code, c.ci, readFile(t, out), stdout)
		}
	}
}

// WHY: a failed read of the base's file is no file: the step stops rather
// than run with no gate off, or with whatever GitHub printed.
func TestTheGatesStepStopsWhenGitHubFailsToGiveTheOffFile(t *testing.T) {
	step := stepRun(t, checkWorkflow, "Which gates judge this change?")
	gh := fakeGitHub(t,
		route{"GET repos/o/r/pulls/1/files?*", []string{`[{"filename": "internal/x.go", "status": "modified"}]`}},
		route{"GET repos/o/r/contents/.rumblestrip/gates.json?ref=b1", []string{httpError(403, "Resource not accessible by integration")}},
	)
	out := filepath.Join(t.TempDir(), "output")
	stdout, code, _ := runStep(t, step.with(dockerFake, gh), "AUTHOR=octo", "PR=1", "HEAD_SHA=c1", "BASE_SHA=b1", "IMAGE=img",
		"RUMBLESTRIP="+built(t, "rumblestrip"), "GITHUB_OUTPUT="+out)
	if _, err := os.Stat(out); code == 0 || err == nil || !strings.Contains(stdout, "gh: Resource not accessible by integration (HTTP 403)") {
		t.Errorf("exit %d, output written %v; want the step to stop before any output, with GitHub's words:\n%s", code, err == nil, stdout)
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
			"APP="+c.app, "RUMBLESTRIP="+built(t, "rumblestrip"), "UPDATE="+c.update, "PR=7", "HEAD=abc", "BASE=main", "OWNER=octo", "APPROVED="+c.approved, "GITHUB_OUTPUT="+out)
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
