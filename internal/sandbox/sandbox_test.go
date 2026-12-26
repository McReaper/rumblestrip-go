package sandbox_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/McReaper/rumblestrip-go/internal/initrepo"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
	"github.com/McReaper/rumblestrip-go/internal/sandbox"
)

const (
	candidate   = "b8809c79b7861441df886cb333ef50f79b1932fc"
	sandboxMain = "1111111111111111111111111111111111111111"
	head        = "101f94dd58316159aa13d77eb6dd5254e78a5178"
	sandboxAPI  = "repos/McReaper/rumblestrip-sandbox/"
	pr69        = "https://github.com/McReaper/rumblestrip-sandbox/pull/69"
	renovate    = ".github/workflows/rumblestrip-renovate.yml"
)

// WHY: a call gets its method and path's answers in turn, the last one
// again once the others are used. One with no answer is a 404, as GitHub
// answers for a file the repository lacks.
type fakeGitHub struct {
	answers map[string][]string
	calls   []ghapi.Request
}

func (f *fakeGitHub) Call(_ context.Context, r ghapi.Request) ([]byte, error) {
	f.calls = append(f.calls, r)
	key := r.Method + " " + r.Path
	queue, ok := f.answers[key]
	if !ok {
		return nil, &ghapi.HTTPError{Status: http.StatusNotFound, Message: "Not Found (HTTP 404): " + key}
	}
	if len(queue) > 1 {
		f.answers[key] = queue[1:]
	}
	return []byte(queue[0]), nil
}

func (f *fakeGitHub) body(t *testing.T, key string) map[string]any {
	t.Helper()
	for _, r := range f.calls {
		if r.Method+" "+r.Path != key {
			continue
		}
		var got map[string]any
		if err := json.Unmarshal(r.Body, &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	t.Fatalf("no call %s", key)
	return nil
}

// WHY: the sandbox's pull request #69 moved it to v0.10.0 by hand, and
// its answers are what a passing check reads.
func recorded(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func workflows(t *testing.T, v initrepo.Version) map[string]string {
	t.Helper()
	fs, err := initrepo.WorkflowsAt([]byte("      owner: McReaper\n      updates-bot: rumblestrip-updates[bot]\n"), v)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range fs {
		out[f.Path] = string(f.Content)
	}
	return out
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

// WHY: GitHub answers as for #69, from a60e478, where two callers move
// by their pin. The third, which init writes since, is at the candidate
// already, as #69's sheet lists two.
func sandboxAnswers(t *testing.T) map[string][]string {
	t.Helper()
	was := workflows(t, initrepo.Version{Tag: "v0.8.3-0.20261223122959-a60e478309fe", Commit: "a60e478309fe390c1a4b71587efa0adbd8d57440"})
	was[renovate] = workflows(t, initrepo.Version{Tag: "v0.10.0", Commit: candidate})[renovate]
	answers := map[string][]string{
		"GET repos/McReaper/rumblestrip-go/compare/main..." + candidate:          {`{"status": "behind"}`},
		"GET " + sandboxAPI + "branches/main":                                    {`{"commit": {"sha": "` + sandboxMain + `", "commit": {"tree": {"sha": "maintree"}}}}`},
		"POST " + sandboxAPI + "git/trees":                                       {`{"sha": "newtree"}`},
		"POST " + sandboxAPI + "git/commits":                                     {`{"sha": "` + head + `"}`},
		"POST " + sandboxAPI + "git/refs":                                        {`{"ref": "refs/heads/rumblestrip-candidate-b8809c79b786"}`},
		"POST " + sandboxAPI + "pulls":                                           {`{"number": 69, "html_url": "` + pr69 + `"}`},
		"GET " + sandboxAPI + "actions/runs?event=pull_request&head_sha=" + head: {`{"workflow_runs": [{"id": 2, "path": ".github/workflows/other.yml", "status": "completed"}]}`, recorded(t, "runs.json")},
		"GET " + sandboxAPI + "actions/runs/51881906773/jobs?per_page=100":       {recorded(t, "jobs.json")},
		"GET " + sandboxAPI + "issues/69/comments?per_page=100":                  {recorded(t, "comments.json")},
	}
	for p, content := range was {
		answers["GET "+sandboxAPI+"contents/"+p+"?ref="+sandboxMain] = []string{contents(t, content)}
	}
	return answers
}

type world struct {
	github      *fakeGitHub
	unpublished bool
	pauses      int
}

func newWorld(t *testing.T) *world {
	t.Helper()
	return &world{github: &fakeGitHub{answers: sandboxAnswers(t)}}
}

func (w *world) check() sandbox.Check {
	return sandbox.Check{
		API: w.github,
		Published: func(_ context.Context, tag string) (bool, error) {
			return !w.unpublished && tag == "sha-"+candidate, nil
		},
		Release: func(_ context.Context, commit string) (string, error) {
			if commit != candidate {
				return "", os.ErrNotExist
			}
			return "v0.10.0", nil
		},
		Pause: func(time.Duration) { w.pauses++ },
		Tries: 3,
	}
}

func TestACandidateThatPassesLeavesTheOwnerItsApprovalAndMerge(t *testing.T) {
	w := newWorld(t)
	r, err := w.check().Run(t.Context(), candidate)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"The candidate: v0.10.0 (" + candidate + "), on main, and its image is published.",
		"Opened " + pr69 + ": it moves .github/workflows/rumblestrip.yml, .github/workflows/rumblestrip-approval.yml to v0.10.0.",
		"Its run: https://github.com/McReaper/rumblestrip-sandbox/actions/runs/51881906773",
		"The jobs: 23 of 24 passed; Merge: skipped.",
		"The review sheet: - Rumblestrip moves to v0.10.0 (`.github/workflows/rumblestrip-approval.yml`, `.github/workflows/rumblestrip.yml`)",
		"Check's status: ✅ Every check passes. **Waiting for you:** read what is below, approve the pull request, then merge it: it changes the CI, which Rumblestrip may not.",
		"Left for the owner: approve and merge " + pr69 + ", then tag " + candidate + ". GitHub refuses the approval of whoever opened the pull request (#126): if that is the owner, they merge it without one.",
	}
	if diff := cmp.Diff(want, r.Seen); diff != "" || len(r.Problems) > 0 {
		t.Errorf("seen (-want +got):\n%s\nproblems: %v", diff, r.Problems)
	}
	if w.pauses != 1 {
		t.Errorf("paused %d times, want once: the run shows on the second look", w.pauses)
	}
	tree := w.github.body(t, "POST "+sandboxAPI+"git/trees")
	files, ok := tree["tree"].([]any)
	if !ok || tree["base_tree"] != "maintree" || len(files) != 2 {
		t.Errorf("the tree holds %v, want the two callers that move, on the sandbox's main", tree)
	}
	pull := w.github.body(t, "POST "+sandboxAPI+"pulls")
	if pull["title"] != "ci: Rumblestrip at v0.10.0" || pull["head"] != "rumblestrip-candidate-b8809c79b786" || pull["base"] != "main" {
		t.Errorf("the pull request is %v", pull)
	}
}

// WHY: the cases change the sheet Rumblestrip wrote on #69.
func recordedSheet(t *testing.T) string {
	t.Helper()
	var got []struct {
		Body string `json:"body"`
	}
	if err := json.Unmarshal([]byte(recorded(t, "comments.json")), &got); err != nil || len(got) != 1 {
		t.Fatalf("comments.json: %v, %v", got, err)
	}
	return got[0].Body
}

func comment(t *testing.T, body string) string {
	t.Helper()
	data, err := json.Marshal([]map[string]string{{"body": body}})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// WHY: a caller that changes beyond its pin, a step more, is a change to
// the CI the sheet lists as such, not the new Rumblestrip.
func TestACallerChangedBeyondItsPinIsListedAsAChangeToTheCI(t *testing.T) {
	w := newWorld(t)
	approval := ".github/workflows/rumblestrip-approval.yml"
	was := workflows(t, initrepo.Version{Tag: "v0.8.3-0.20261223122959-a60e478309fe", Commit: "a60e478309fe390c1a4b71587efa0adbd8d57440"})[approval]
	w.github.answers["GET "+sandboxAPI+"contents/"+approval+"?ref="+sandboxMain] = []string{contents(t, "# an older caller\n"+was)}
	sheet := strings.Replace(recordedSheet(t), "- Rumblestrip moves to v0.10.0 (`"+approval+"`, ", "- the CI or the code owners changed (`"+approval+"`)\n- Rumblestrip moves to v0.10.0 (", 1)
	w.github.answers["GET "+sandboxAPI+"issues/69/comments?per_page=100"] = []string{comment(t, sheet)}
	r, err := w.check().Run(t.Context(), candidate)
	if err != nil || len(r.Problems) > 0 {
		t.Errorf("problems %q, %v", r.Problems, err)
	}
}

func withJob(t *testing.T, name, conclusion string) string {
	t.Helper()
	var got struct {
		Jobs []map[string]any `json:"jobs"`
	}
	if err := json.Unmarshal([]byte(recorded(t, "jobs.json")), &got); err != nil {
		t.Fatal(err)
	}
	for _, j := range got.Jobs {
		if j["name"] == name {
			j["conclusion"] = conclusion
		}
	}
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// WHY: each case changes one thing of #69's, which the check must not pass.
func TestTheCheckSaysWhatTheRunShowedWrong(t *testing.T) {
	answer := func(key, body string) func(w *world) {
		return func(w *world) { w.github.answers["GET "+sandboxAPI+key] = []string{body} }
	}
	const jobs, comments = "actions/runs/51881906773/jobs?per_page=100", "issues/69/comments?per_page=100"
	sheet := recordedSheet(t)
	for name, c := range map[string]struct {
		change func(w *world)
		want   string
	}{
		"a gate fails":        {answer(jobs, withJob(t, "Pull request / Tests", "failure")), "Tests: failure, not success"},
		"Merge runs":          {answer(jobs, withJob(t, "Pull request / Merge", "success")), "Merge ran (success)"},
		"Check fails":         {answer(jobs, withJob(t, "Pull request / Check", "failure")), "Check didn't pass"},
		"no pin move":         {answer(comments, comment(t, strings.Replace(sheet, "Rumblestrip moves to v0.10.0", "the CI or the code owners changed", 1))), "the review sheet doesn't say that Rumblestrip moves to v0.10.0 for .github/workflows/rumblestrip.yml"},
		"another candidate's": {answer(comments, comment(t, strings.Replace(sheet, "moves to v0.10.0", "moves to v0.9.0", 1))), "doesn't say that Rumblestrip moves to v0.10.0"},
		"a pin move unlisted": {answer(comments, comment(t, strings.Replace(sheet, ", `.github/workflows/rumblestrip.yml`", "", 1))), "doesn't say that Rumblestrip moves to v0.10.0 for .github/workflows/rumblestrip.yml"},
		"a new caller unlisted": {func(w *world) {
			delete(w.github.answers, "GET "+sandboxAPI+"contents/"+renovate+"?ref="+sandboxMain)
		}, "the review sheet doesn't list " + renovate},
		"another status": {answer(comments, comment(t, strings.Replace(sheet, "**Waiting for you:** read what is below, approve the pull request, then merge it: it changes the CI, which Rumblestrip may not.", "Rumblestrip merges it now.", 1))), "Check's status doesn't ask the owner"},
		"no sheet":       {answer(comments, "[]"), "no review sheet on " + pr69},
	} {
		w := newWorld(t)
		c.change(w)
		r, err := w.check().Run(t.Context(), candidate)
		if err != nil || !strings.Contains(strings.Join(r.Problems, "\n"), c.want) {
			t.Errorf("%s: problems %q, %v; want %q", name, r.Problems, err, c.want)
		}
		if len(r.Seen) > 0 && strings.HasPrefix(r.Seen[len(r.Seen)-1], "Left for the owner") {
			t.Errorf("%s: the owner is told to merge it", name)
		}
	}
}

// WHY: the status the check expects is the one Check writes: a reword of
// rumblestrip-check.yml fails here, not on the sandbox before a tag.
func TestTheStatusItExpectsIsTheOneCheckWrites(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "rumblestrip-check.yml"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`\[ "\$APPROVAL" = waiting \]; then\n\s*status="([^"]+)"`).FindSubmatch(data)
	if m == nil {
		t.Fatal("rumblestrip-check.yml writes no status for a change to the CI waiting for the owner")
	}
	sheet := recordedSheet(t)
	_, rest, _ := strings.Cut(sheet, "status -->\n")
	recordedStatus, _, _ := strings.Cut(rest, "\n")
	w := newWorld(t)
	w.github.answers["GET "+sandboxAPI+"issues/69/comments?per_page=100"] = []string{comment(t, strings.Replace(sheet, recordedStatus, string(m[1]), 1))}
	r, err := w.check().Run(t.Context(), candidate)
	if err != nil || len(r.Problems) > 0 {
		t.Errorf("Check's own status: %v, %v", r.Problems, err)
	}
}

func TestTheCheckOpensNothingForACandidateThatCantRun(t *testing.T) {
	for name, c := range map[string]struct {
		change func(w *world)
		want   string
	}{
		"off main": {func(w *world) {
			w.github.answers["GET repos/McReaper/rumblestrip-go/compare/main..."+candidate] = []string{`{"status": "ahead"}`}
		}, "b8809c7 isn't on main (GitHub says it is ahead of it)"},
		"no image": {func(w *world) { w.unpublished = true }, "ghcr.io/mcreaper/rumblestrip:sha-" + candidate + " isn't published yet"},
		"no updates bot": {func(w *world) {
			key := "GET " + sandboxAPI + "contents/.github/workflows/rumblestrip.yml?ref=" + sandboxMain
			w.github.answers[key] = []string{contents(t, "      owner: McReaper\n")}
		}, "the sandbox's callers can't move to v0.10.0: rumblestrip.yml names no updates bot"},
		"no caller": {func(w *world) {
			delete(w.github.answers, "GET "+sandboxAPI+"contents/.github/workflows/rumblestrip.yml?ref="+sandboxMain)
		}, "the sandbox has no .github/workflows/rumblestrip.yml"},
		"at the candidate already": {func(w *world) {
			for p, content := range workflows(t, initrepo.Version{Tag: "v0.10.0", Commit: candidate}) {
				w.github.answers["GET "+sandboxAPI+"contents/"+p+"?ref="+sandboxMain] = []string{contents(t, content)}
			}
		}, "the sandbox's callers pin the candidate already: nothing moves"},
	} {
		w := newWorld(t)
		c.change(w)
		_, err := w.check().Run(t.Context(), candidate)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
		for _, r := range w.github.calls {
			if r.Method != http.MethodGet {
				t.Errorf("%s: it called %s %s", name, r.Method, r.Path)
			}
		}
	}
}

func TestTheCheckSaysWhenItCantOpenOrTheRunDoesntEnd(t *testing.T) {
	w := newWorld(t)
	delete(w.github.answers, "POST "+sandboxAPI+"git/refs")
	if _, err := w.check().Run(t.Context(), candidate); err == nil || !strings.Contains(err.Error(), "the sandbox's branch rumblestrip-candidate-b8809c79b786") {
		t.Errorf("a branch GitHub refuses: %v", err)
	}
	w = newWorld(t)
	w.github.answers["GET "+sandboxAPI+"actions/runs?event=pull_request&head_sha="+head] = []string{`{"workflow_runs": [{"id": 1, "path": ".github/workflows/rumblestrip.yml", "status": "in_progress"}]}`}
	if _, err := w.check().Run(t.Context(), candidate); err == nil || !strings.Contains(err.Error(), "finished in 1m0s") || w.pauses != 3 {
		t.Errorf("a run that doesn't end: %v, after %d pauses", err, w.pauses)
	}
}
