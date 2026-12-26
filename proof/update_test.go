package proof_test

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	rscheck "github.com/McReaper/rumblestrip-go/internal/check"
)

const checkWorkflow = "../.github/workflows/rumblestrip-check.yml"

func stepOutput(t *testing.T, s workflowStep, env ...string) (string, int) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "output")
	_, code, _ := runStep(t, s, append(env, "GITHUB_OUTPUT="+out)...)
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data)), code
}

// WHY: a bot's dependency update has no agent's work to judge, so only what
// shows the update works runs on it: the tests, which build the code, the
// spec, the dependencies, and Rumblestrip's files, which a move of
// Rumblestrip's pin leaves out of step if Renovate misses one. Rumblestrip
// asks GitHub only about a bot's pull request.
func TestABotsDependencyUpdateRunsOnlyWhatShowsItWorks(t *testing.T) {
	update := botPR{files: []map[string]string{changed("go.mod", ""), changed("go.sum", "")}}
	for login, want := range map[string]string{
		dependabot: "update=true", "renovate[bot]": "update=true", "rumblestrip-updates[bot]": "update=true",
		"t7-companion-maintainer[bot]": "update=false", "octo": "update=false",
	} {
		update.author, update.updatesBot = login, "rumblestrip-updates[bot]"
		update.commits = []map[string]any{commitBy(login, "web-flow")}
		if got, asked := updateVerdict(t, update); got != want || asked != (want == "update=true") {
			t.Errorf("a pull request by %s: %q, asked Rumblestrip %v, want %q", login, got, asked, want)
		}
	}
	update.author, update.updatesBot = "rumblestrip-updates[bot]", ""
	if got, _ := updateVerdict(t, update); got != "update=false" {
		t.Errorf("an App no caller names as its updates bot: %q", got)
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
		verdict, _ := updateVerdict(t, c.pr)
		names := make([]string, 0, len(c.pr.files))
		for _, f := range c.pr.files {
			names = append(names, f["filename"])
		}
		if got := plannedGates(t, strings.TrimPrefix(verdict, "update="), names...); len(got) != c.gates {
			t.Errorf("a bot's branch with %s: %s, %d gates, want %d: %v", c.name, verdict, len(got), c.gates, got)
		}
	}
}

const dependabot = "dependabot[bot]"

// WHY: a pull request as GitHub lists it: who opened it, its commits and
// the files it changes, with their diffs; the caller's updates bot; and the
// commit the run judges, c1 unless named.
type botPR struct {
	author, updatesBot, head string
	commits                  []map[string]any
	files                    []map[string]string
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

// WHY: the step's docker runs the rumblestrip built here, as the image
// would.
const updateStepFake = `docker() {
  echo "docker $*" >> "$LOG"
  while [ "$1" != "$IMAGE" ]; do shift; done
  shift 2
  "$RUMBLESTRIP" "$@"
}
`

func updateVerdict(t *testing.T, pr botPR) (string, bool) {
	t.Helper()
	commits, err := json.Marshal(pr.commits)
	if err != nil {
		t.Fatal(err)
	}
	files, err := json.Marshal(pr.files)
	if err != nil {
		t.Fatal(err)
	}
	if pr.head == "" {
		pr.head = "c1"
	}
	gh := fakeGitHub(t,
		route{"GET repos/o/r/pulls/1/commits?*", []string{string(commits)}},
		route{"GET repos/o/r/pulls/1/files?*", []string{string(files)}},
	)
	out := filepath.Join(t.TempDir(), "output")
	step := stepRun(t, checkWorkflow, "Is it a bot's dependency update?")
	stdout, code, log := runStep(t, step.with(updateStepFake, gh), "AUTHOR="+pr.author, "UPDATES_BOT="+pr.updatesBot, "PR=1", "HEAD_SHA="+pr.head,
		"IMAGE=ghcr.io/mcreaper/rumblestrip:sha-abc", "RUMBLESTRIP="+built(t, "rumblestrip"), "GITHUB_OUTPUT="+out)
	got, err := os.ReadFile(out)
	if code != 0 || err != nil {
		t.Fatalf("the step: exit %d, %v\n%s", code, err, stdout)
	}
	var ran string
	for line := range strings.Lines(log) {
		if strings.HasPrefix(line, "docker ") {
			ran += line
		}
	}
	if want := "docker run --rm --env GH_TOKEN ghcr.io/mcreaper/rumblestrip:sha-abc rumblestrip update --repo o/r --pr 1 --bot " + pr.author + " --head " + pr.head + "\n"; ran != "" && ran != want {
		t.Errorf("the step ran %q, want %q", ran, want)
	}
	return strings.TrimSpace(string(got)), ran != ""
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
		if got, _ := plannedWithOff(t, gatesStep{update: "false", files: files}); len(got) != 21 {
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

func plannedGateJobs(t *testing.T, update string, names ...string) []rscheck.Gate {
	t.Helper()
	files := make([]map[string]string, 0, len(names))
	for _, name := range names {
		files = append(files, changed(name, ""))
	}
	gates, _ := plannedWithOff(t, gatesStep{update: update, files: files})
	return gates
}

func renamed(from, to string) map[string]string {
	return map[string]string{"filename": to, "previous_filename": from, "status": "renamed"}
}

// WHY: what the gates step reads: whether a bot wrote the change, the files
// it touches, and the base's .rumblestrip/gates.json, if any.
type gatesStep struct {
	update  string
	files   []map[string]string
	offFile string
}

// WHY: GitHub answers the files the change touches, and the base's
// .rumblestrip/gates.json as its contents API gives a file, base64 in
// lines of 60 characters, or a 404 without one.
func (g gatesStep) github(t *testing.T) github {
	t.Helper()
	off := httpError(404, "Not Found")
	if g.offFile != "" {
		content := base64.StdEncoding.EncodeToString([]byte(g.offFile))
		var lines strings.Builder
		for ; len(content) > 60; content = content[60:] {
			lines.WriteString(content[:60] + "\n")
		}
		lines.WriteString(content + "\n")
		off = jsonOf(t, map[string]string{"name": "gates.json", "path": ".rumblestrip/gates.json", "type": "file", "encoding": "base64", "content": lines.String()})
	}
	return fakeGitHub(t,
		route{"GET repos/o/r/pulls/1/files", []string{jsonOf(t, g.files)}},
		route{"GET repos/o/r/contents/.rumblestrip/gates.json?ref=b1", []string{off}},
	)
}

func plannedWithOff(t *testing.T, g gatesStep) ([]rscheck.Gate, string) {
	t.Helper()
	step := stepRun(t, checkWorkflow, "Which gates judge this change?")
	got, code := stepOutput(t, step.with("", g.github(t)), "UPDATE="+g.update, "PR=1", "BASE_SHA=b1")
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
	gates, off := plannedWithOff(t, gatesStep{update: "false", files: []map[string]string{changed("internal/x.go", "")}, offFile: `{"off": {"go-arch-lint": "Rumblestrip is laid out by command"}}`})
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
	gh := fakeGitHub(t,
		route{"GET repos/o/r/pulls/1/files", []string{`[{"filename": "internal/x.go", "status": "modified"}]`}},
		route{"GET repos/o/r/contents/.rumblestrip/gates.json?ref=b1", []string{httpError(503, "No server is currently available")}},
	)
	out := filepath.Join(t.TempDir(), "output")
	stdout, code, _ := runStep(t, step.with("", gh), "UPDATE=false", "PR=1", "BASE_SHA=b1", "GITHUB_OUTPUT="+out)
	if _, err := os.Stat(out); code == 0 || err == nil || !strings.Contains(stdout, "gh: No server is currently available (HTTP 503)") {
		t.Errorf("exit %d, output written %v; want the step to stop before any output, with GitHub's words:\n%s", code, err == nil, stdout)
	}
}

// WHY: a bot's dependency update gets Rumblestrip's comment and labels
// only when something of the owner's waits, or waited, so the owner reads
// what they approve: a pin in .github/, a new power. One that changes
// nothing of theirs merges without a word. The sheet's job says too
// whether the change touches the workflows, which only the owner merges.
func TestABotsDependencyUpdateGetsACommentOnlyWhenSomethingWaitsForTheOwner(t *testing.T) {
	sheet := stepRun(t, checkWorkflow, "Post the review sheet and the owner's approval status")
	fake := `rumblestrip() {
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
		changes, ci                   string
	}{
		{"true", "none", "", "success", false, "go.mod", "false"},
		{"true", "none", "yes", "success", true, "go.mod", "false"},
		{"true", "waiting", "", "pending", true, ".github/workflows/rumblestrip.yml", "true"},
		{"true", "approved", "yes", "success", true, "go.mod", "false"},
		{"false", "waiting", "", "pending", true, "go.mod", "false"},
	} {
		comments := []map[string]any{{"id": 41, "user": map[string]string{"login": "octo"}, "body": "Looks right to me."}}
		if c.before != "" {
			comments = append(comments, map[string]any{"id": 42, "user": map[string]string{"login": "github-actions[bot]"}, "body": "<!-- rumblestrip -->\n<!-- rumblestrip status -->\n✅ Every check passes."})
		}
		gh := fakeGitHub(t,
			route{"GET repos/o/r/issues/7/comments?per_page=100", []string{jsonOf(t, comments)}},
			route{"POST repos/o/r/statuses/abc", []string{`{"state": "success", "context": "Rumblestrip / Owner approval"}`}},
			route{"GET repos/o/r/pulls/7/files?per_page=100", []string{jsonOf(t, []map[string]string{changed(c.changes, "")})}},
		)
		out := filepath.Join(t.TempDir(), "output")
		_, code, log := runStep(t, sheet.with(fake, gh), "UPDATE="+c.update, "STATE="+c.state, "PR=7", "HEAD=abc", "BASE=main", "OWNER=octo", "APPROVED=false", "GITHUB_OUTPUT="+out)
		commented := strings.Contains(log, "rumblestrip comment")
		if status, ci := gh.field(t, "state"), strings.Contains(readFile(t, out), "ci="+c.ci+"\n"); code != 0 || commented != c.comments || status != c.status || !ci {
			t.Errorf("update %s, approval %s, commented before %q: exit %d, commented %v, want %v; status %s, want %s; ci=%s %v:\n%s", c.update, c.state, c.before, code, commented, c.comments, status, c.status, c.ci, ci, log)
		}
	}
}
