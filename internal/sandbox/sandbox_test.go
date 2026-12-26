package sandbox_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/McReaper/rumblestrip-go/internal/ci"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
	"github.com/McReaper/rumblestrip-go/internal/review"
	"github.com/McReaper/rumblestrip-go/internal/sandbox"
)

const (
	candidate  = "b8809c79b7861441df886cb333ef50f79b1932fc"
	current    = "a60e478309fe390c1a4b71587efa0adbd8d57440"
	head       = "101f94dd58316159aa13d77eb6dd5254e78a5178"
	base       = "3d624f4c03fb859abb5f3725425c0406396415dd"
	sandboxAPI = "repos/McReaper/rumblestrip-sandbox/"
	homeAPI    = "repos/McReaper/rumblestrip-go/"
	pr69       = "https://github.com/McReaper/rumblestrip-sandbox/pull/69"
	pseudo     = "v0.10.1-0.20261226120000-b8809c79b786"
	jobsKey    = "GET " + sandboxAPI + "actions/runs/51881906773/jobs?per_page=100"
	sheetKey   = "GET " + sandboxAPI + "issues/69/comments?per_page=100"
	filesKey   = "GET " + sandboxAPI + "pulls/69/files?per_page=100"
	runsKey    = "GET " + sandboxAPI + "actions/runs?event=pull_request&head_sha=" + head
)

// WHY: a call gets its path's answers in turn, the last one again once
// the others are used. One with no answer is a 404, as GitHub answers for
// a file the repository lacks.
type fakeGitHub struct {
	answers map[string][]string
	calls   []string
}

func (f *fakeGitHub) Call(_ context.Context, r ghapi.Request) ([]byte, error) {
	key := r.Method + " " + r.Path
	f.calls = append(f.calls, key)
	queue, ok := f.answers[key]
	if !ok {
		return nil, &ghapi.HTTPError{Status: http.StatusNotFound, Message: "Not Found (HTTP 404): " + key}
	}
	if len(queue) > 1 {
		f.answers[key] = queue[1:]
	}
	return []byte(queue[0]), nil
}

// WHY: the sandbox's pull request #69 moved it to v0.10.0 by hand, and
// GitHub's answers on it are what a passing check reads.
func recorded(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// WHY: GitHub cuts a file's base64 into lines.
func contents(t *testing.T, content string) string {
	t.Helper()
	b64 := base64.StdEncoding.EncodeToString([]byte(content))
	var lines []string
	for len(b64) > 60 {
		lines, b64 = append(lines, b64[:60]), b64[60:]
	}
	data, err := json.Marshal(map[string]string{"content": strings.Join(append(lines, b64), "\n") + "\n"})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func sandboxAnswers(t *testing.T) map[string][]string {
	t.Helper()
	pinned := "    uses: McReaper/rumblestrip-go/.github/workflows/rumblestrip-check.yml@" + current + " # v0.8.3-0.20261223122959-a60e478309fe\n"
	return map[string][]string{
		"GET " + sandboxAPI + "pulls/69": {recorded(t, "pull.json")},
		filesKey:                         {recorded(t, "files.json")},
		"GET " + homeAPI + "compare/main..." + candidate:                            {`{"status": "behind"}`},
		"GET " + sandboxAPI + "contents/.github/workflows/rumblestrip.yml?ref=main": {contents(t, pinned)},
		"GET " + homeAPI + "compare/" + candidate + "..." + current:                 {`{"status": "behind"}`},
		runsKey: {strings.Replace(recorded(t, "runs.json"), `"workflow_runs": [`, `"workflow_runs": [{"id": 2, "path": ".github/workflows/other.yml", "head_sha": "`+head+`", "status": "in_progress"},`, 1)},
		"GET " + sandboxAPI + "contents/.rumblestrip/gates.json?ref=" + base: {contents(t, `{"off": {"psscriptanalyzer": "The sandbox has no PowerShell script."}}`)},
		jobsKey:  {recorded(t, "jobs.json")},
		sheetKey: {recorded(t, "comments.json")},
	}
}

type world struct {
	github      *fakeGitHub
	unpublished bool
	at          string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	return &world{github: &fakeGitHub{answers: sandboxAnswers(t)}, at: candidate}
}

func (w *world) set(key, answer string) { w.github.answers[key] = []string{answer} }

func (w *world) check() sandbox.Check {
	return sandbox.Check{
		API: w.github,
		Published: func(_ context.Context, tag string) (bool, error) {
			return !w.unpublished && tag == "sha-"+candidate, nil
		},
		At: func(context.Context) (string, error) { return w.at, nil },
	}
}

func TestThePullRequestThatMovedTheSandboxToV0100Passes(t *testing.T) {
	w := newWorld(t)
	r, err := w.check().Run(t.Context(), 69)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"The pull request: " + pr69 + ", at 101f94d, moves Rumblestrip to v0.10.0 (" + candidate + ").",
		"The candidate: on main, its image published, and newer than a60e478, the sandbox's pin.",
		"Its run: https://github.com/McReaper/rumblestrip-sandbox/actions/runs/51881906773",
		"The jobs: 23 of 23 planned passed; Merge: skipped.",
		"The review sheet: Rumblestrip moves to v0.10.0.",
		"Check's status: ✅ Every check passes. **Waiting for you:** read what is below, approve the pull request, then merge it: it changes the CI, which Rumblestrip may not.",
		"Left for the owner: approve and merge " + pr69 + ", then tag " + candidate + ". GitHub refuses the approval of whoever opened the pull request (#126): if that is the owner, they merge it without one.",
	}
	if diff := cmp.Diff(want, r.Seen); diff != "" || len(r.Problems) > 0 {
		t.Errorf("seen (-want +got):\n%s\nproblems: %v", diff, r.Problems)
	}
}

// WHY: the candidate's own init pins a commit no release tags yet, so its
// pseudo-version is what the pins and the sheet name.
func TestACandidateNamedByItsPseudoVersionPasses(t *testing.T) {
	w := newWorld(t)
	w.set(filesKey, strings.ReplaceAll(recorded(t, "files.json"), candidate+" # v0.10.0", candidate+" # "+pseudo))
	w.set(sheetKey, strings.ReplaceAll(recorded(t, "comments.json"), "v0.10.0", pseudo))
	r, err := w.check().Run(t.Context(), 69)
	if err != nil || len(r.Problems) > 0 {
		t.Errorf("problems %q, %v", r.Problems, err)
	}
}

// WHY: each case edits one job of #69's run: edit returns false to drop it.
func editJob(t *testing.T, name string, edit func(j map[string]any) bool) string {
	t.Helper()
	var got struct {
		Jobs []map[string]any `json:"jobs"`
	}
	if err := json.Unmarshal([]byte(recorded(t, "jobs.json")), &got); err != nil {
		t.Fatal(err)
	}
	var kept []map[string]any
	for _, j := range got.Jobs {
		if j["name"] != name || edit(j) {
			kept = append(kept, j)
		}
	}
	data, err := json.Marshal(map[string]any{"jobs": kept})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func ended(conclusion string) func(j map[string]any) bool {
	return func(j map[string]any) bool { j["conclusion"] = conclusion; return true }
}

func dropped(map[string]any) bool { return false }

// WHY: each case changes one answer of #69's, which the judge must not pass.
func TestTheJudgeSaysWhatTheRunShowedWrong(t *testing.T) {
	sheet := recorded(t, "comments.json")
	gatesJSON := "GET " + sandboxAPI + "contents/.rumblestrip/gates.json?ref=" + base
	for name, c := range map[string]struct {
		key, answer, want string
	}{
		"a gate fails":        {jobsKey, editJob(t, "Pull request / Tests", ended("failure")), "Tests: failure, not success"},
		"a short gate matrix": {jobsKey, editJob(t, "Pull request / Mutation", dropped), "Mutation didn't run, though the candidate plans it"},
		"a missing Merge":     {jobsKey, editJob(t, "Pull request / Merge", dropped), "Merge is absent, not skipped"},
		"a renamed Merge": {jobsKey, editJob(t, "Pull request / Merge", func(j map[string]any) bool {
			j["name"] = "Pull request / Merge it"
			return true
		}), "Merge it ran, which the candidate doesn't plan"},
		"Merge runs":           {jobsKey, editJob(t, "Pull request / Merge", ended("success")), "Merge is success, not skipped"},
		"Check fails":          {jobsKey, editJob(t, "Pull request / Check", ended("failure")), "Check: failure, not success"},
		"a gate kept off runs": {gatesJSON, contents(t, `{"off": {"psscriptanalyzer": "", "mutate": ""}}`), "Mutation ran, which the candidate doesn't plan"},
		"no pin move":          {sheetKey, strings.Replace(sheet, "Rumblestrip moves to v0.10.0", "the CI or the code owners changed", 1), "the review sheet doesn't say that Rumblestrip moves to v0.10.0"},
		"another version":      {sheetKey, strings.Replace(sheet, "moves to v0.10.0", "moves to "+pseudo, 1), "the review sheet doesn't say that Rumblestrip moves to v0.10.0"},
		"another status":       {sheetKey, strings.Replace(sheet, "**Waiting for you:** read what is below, approve the pull request, then merge it: it changes the CI, which Rumblestrip may not.", "Rumblestrip merges it now.", 1), "Check's status doesn't ask the owner"},
		"no sheet":             {sheetKey, "[]", "no review sheet on " + pr69},
	} {
		w := newWorld(t)
		w.set(c.key, c.answer)
		r, err := w.check().Run(t.Context(), 69)
		if err != nil || !strings.Contains(strings.Join(r.Problems, "\n"), c.want) {
			t.Errorf("%s: problems %q, %v; want %q", name, r.Problems, err, c.want)
		}
		if len(r.Seen) > 0 && strings.HasPrefix(r.Seen[len(r.Seen)-1], "Left for the owner") {
			t.Errorf("%s: the owner is told to merge it", name)
		}
	}
}

func TestTheJudgeRefusesAPullRequestItCantJudge(t *testing.T) {
	files := recorded(t, "files.json")
	for name, c := range map[string]struct {
		change func(w *world)
		want   string
	}{
		"off main": {func(w *world) { w.set("GET "+homeAPI+"compare/main..."+candidate, `{"status": "ahead"}`) }, "b8809c7 isn't on main (GitHub says it is ahead of it), and ci.yml publishes Rumblestrip's image for main's commits alone: push it and merge it first"},
		"no image": {func(w *world) { w.unpublished = true }, "ghcr.io/mcreaper/rumblestrip:sha-" + candidate + " isn't published yet"},
		// WHY: the judge plans the gates from its own code, the clone's.
		"a clone at another commit": {func(w *world) { w.at = current }, "this clone is at a60e478, not at b8809c7, the candidate: run git checkout " + candidate + " here, then this again"},
		"a downgrade": {func(w *world) {
			w.set("GET "+homeAPI+"compare/"+candidate+"..."+current, `{"status": "ahead"}`)
		}, "b8809c7 is no newer than a60e478, which the sandbox's main pins"},
		"the sandbox's own pin": {func(w *world) {
			w.set("GET "+homeAPI+"compare/"+candidate+"..."+current, `{"status": "identical"}`)
		}, "b8809c7 is no newer than a60e478"},
		"two commits": {func(w *world) {
			w.set(filesKey, strings.Replace(files, "rumblestrip-check.yml@"+candidate, "rumblestrip-check.yml@"+current, 1))
		}, pr69 + " moves Rumblestrip's pins to 2 commits, not one"},
		"no pin": {func(w *world) { w.set(filesKey, "[]") }, "moves Rumblestrip's pins to 0 commits, not one"},
		"a run of an older head": {func(w *world) {
			w.set(runsKey, strings.Replace(recorded(t, "runs.json"), `"head_sha": "`+head, `"head_sha": "`+current, 1))
		}, "no run of .github/workflows/rumblestrip.yml on 101f94d has finished: run this again once it has"},
		"a run that doesn't end": {func(w *world) {
			w.set(runsKey, strings.Replace(recorded(t, "runs.json"), `"status": "completed"`, `"status": "in_progress"`, 1))
		}, "no run of .github/workflows/rumblestrip.yml on 101f94d has finished"},
		"a newer run still going": {func(w *world) {
			w.set(runsKey, strings.Replace(recorded(t, "runs.json"), `"workflow_runs": [`, `"workflow_runs": [{"id": 3, "path": ".github/workflows/rumblestrip.yml", "head_sha": "`+head+`", "status": "queued"},`, 1))
		}, "no run of .github/workflows/rumblestrip.yml on 101f94d has finished"},
	} {
		w := newWorld(t)
		c.change(w)
		r, err := w.check().Run(t.Context(), 69)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
		if len(r.Seen) > 0 && strings.HasPrefix(r.Seen[len(r.Seen)-1], "Left for the owner") {
			t.Errorf("%s: the owner is told to merge it", name)
		}
	}
}

// WHY: a sandbox without gates.json turns no gate off.
func TestWithoutGatesJSONTheJudgeWantsEveryGate(t *testing.T) {
	w := newWorld(t)
	delete(w.github.answers, "GET "+sandboxAPI+"contents/.rumblestrip/gates.json?ref="+base)
	r, err := w.check().Run(t.Context(), 69)
	if err != nil || !strings.Contains(strings.Join(r.Problems, "\n"), "PowerShell scripts didn't run, though the candidate plans it") {
		t.Errorf("problems %q, %v", r.Problems, err)
	}
}

// WHY: the judge wants Check's status as rumblestrip ci verdict writes it
// on a green change to the CI the owner hasn't approved: a reword fails
// here, not before a tag.
func TestTheJudgeReadsTheCheckThisRumblestripShips(t *testing.T) {
	jobs := `{"total_count": 1, "jobs": [{"name": "Pull request / Tests", "conclusion": "success", "html_url": "https://x/1"}]}`
	run := ci.Run{Repo: "o/r", Number: 7, ID: 5, Base: "main", Default: "main", Needs: []string{"success", "success", "success"}, Approval: review.Waiting, ChangesCI: true, HasApp: true}
	v, err := ci.Judge(t.Context(), &fakeGitHub{answers: map[string][]string{"GET repos/o/r/actions/runs/5/jobs?filter=latest&per_page=100&page=1": {jobs}}}, run)
	if err != nil {
		t.Fatal(err)
	}
	w := newWorld(t)
	w.set(sheetKey, strings.Replace(recorded(t, "comments.json"), "✅ Every check passes. **Waiting for you:** read what is below, approve the pull request, then merge it: it changes the CI, which Rumblestrip may not.", v.Status, 1))
	r, err := w.check().Run(t.Context(), 69)
	if err != nil || strings.Contains(strings.Join(r.Problems, "\n"), "Check's status") {
		t.Errorf("this Rumblestrip's status %q: %q, %v", v.Status, r.Problems, err)
	}
}
