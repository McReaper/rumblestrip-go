package ci_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/ci"
	"github.com/McReaper/rumblestrip-go/internal/review"
)

const jobsPath = "GET repos/o/r/actions/runs/5/jobs?filter=latest&per_page=100&page=1"

// WHY: the run's jobs as GitHub lists them, from "conclusion\tname\turl"
// lines, each under the caller's job, beside Check, still running, and
// Merge, which waits for it.
func runJobs(t *testing.T, lines string) string {
	t.Helper()
	jobs := []map[string]any{
		{"name": "Pull request / Check", "status": "in_progress", "conclusion": nil, "html_url": "https://x/check"},
		{"name": "Pull request / Merge", "status": "waiting", "conclusion": nil, "html_url": "https://x/merge"},
	}
	for line := range strings.Lines(lines) {
		f := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		var conclusion any = f[0]
		if f[0] == "" {
			conclusion = nil
		}
		jobs = append(jobs, map[string]any{"name": "Pull request / " + f[1], "status": "completed", "conclusion": conclusion, "html_url": f[2]})
	}
	return jsonOf(t, map[string]any{"total_count": len(jobs), "jobs": jobs})
}

const green = "success\tRumblestrip version\thttps://x/0\nsuccess\tTests\thttps://x/1\nsuccess\tSpec\thttps://x/2\n"

// WHY: run 5 of pull request #7 into main, every job before Check done,
// nothing for the owner to approve, and an App to merge as.
func run() ci.Run {
	return ci.Run{Repo: "o/r", Number: 7, ID: 5, Base: "main", Default: "main", Needs: []string{"success", "success", "success"}, Approval: review.NothingToApprove, HasApp: true}
}

// WHY: Check's status is the owner's line in the comment and the run's
// summary: it names the gates that failed, with their jobs, and says what
// happens next; with every gate green, who merges it and when.
func TestCheckSaysWhichGatesFailedAndWhatComesNext(t *testing.T) {
	for _, c := range []struct {
		name, jobs string
		change     func(*ci.Run)
		status     string
	}{
		{"green", green, func(*ci.Run) {}, "✅ Every check passes. Rumblestrip merges it now."},
		{"waiting for the owner", green, func(r *ci.Run) { r.Approval = review.Waiting }, "✅ Every check passes. **Waiting for you:** read what is below, then approve the pull request; Rumblestrip merges it then."},
		{"stacked", green, func(r *ci.Run) { r.Base = "spec/x" }, "✅ Every check passes. It merges once the pull request below it in the stack has."},
		{"no App", green, func(r *ci.Run) { r.HasApp = false }, "✅ Every check passes. ❌ **No App to merge as:** the repository gives Rumblestrip none. Run `rumblestrip init` again in its clone."},
		{"no App, stacked", green, func(r *ci.Run) { r.HasApp, r.Base = false, "spec/x" }, "✅ Every check passes. It merges once the pull request below it in the stack has."},
		{"a change to the CI", green, func(r *ci.Run) { r.ChangesCI, r.Approval = true, review.Waiting }, "✅ Every check passes. **Waiting for you:** read what is below, approve the pull request, then merge it: it changes the CI, which Rumblestrip may not."},
		{"a change to the CI, approved", green, func(r *ci.Run) { r.ChangesCI, r.Approval = true, review.Approved }, "✅ Every check passes, and you approved it. **Waiting for you:** merge it: it changes the CI, which Rumblestrip may not."},
		{"a gate fails", "success\tRumblestrip version\thttps://x/0\nfailure\tTests\thttps://x/1\nsuccess\tSpec\thttps://x/2\n", func(*ci.Run) {}, "❌ 1 check fails: [Tests](https://x/1). The agent fixes it; the checks run again on its next push."},
		{
			"two fail", "success\tRumblestrip version\thttps://x/0\nfailure\tTests\thttps://x/1\ncancelled\tSpec\thttps://x/2\n", func(r *ci.Run) { r.Approval = review.Waiting },
			"❌ 2 checks fail: [Tests](https://x/1), [Spec](https://x/2). The agent fixes them; the checks run again on its next push. Meanwhile, what is yours to approve is below.",
		},
		{"a gate unfinished", "success\tRumblestrip version\thttps://x/0\n\tTests\thttps://x/1\n", func(*ci.Run) {}, "❌ 1 check fails: [Tests](https://x/1). The agent fixes it; the checks run again on its next push."},
		{"a job before failed unseen", green, func(r *ci.Run) { r.Needs = []string{"success", "success", "failure"} }, "❌ A job of Rumblestrip did not finish: re-run the failed jobs. That is Rumblestrip's or the runner's fault, not the change's."},
	} {
		r := run()
		c.change(&r)
		v, err := ci.Judge(t.Context(), newGitHub(t, map[string]string{jobsPath: runJobs(t, c.jobs)}), r)
		if err != nil || v.Status != c.status || (v.Failed == "") != strings.HasPrefix(c.status, "✅") {
			t.Errorf("%s: %q, failed %q, %v; want %q", c.name, v.Status, v.Failed, err, c.status)
		}
	}
}

// WHY: the run's one summary: the status, the table of every check with
// what it checks and how it went, the gates the owner turned off, then
// each failing gate's section.
func TestCheckWritesTheRunsSummary(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"go-test.row": "Tests\tEvery test passes.\n", "spec.row": "Spec\tEach built scenario passes.\n", "go-test.md": "### ❌ Tests\n\nIt wants: every test passes.\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r := run()
	r.Summary, r.Off = dir, []ci.Off{{Title: "Architecture", Why: "laid out by command"}}
	jobs := "success\tRumblestrip version\thttps://x/0\nfailure\tTests\thttps://x/1\nskipped\tSpec\thttps://x/2\n"
	v, err := ci.Judge(t.Context(), newGitHub(t, map[string]string{jobsPath: runJobs(t, jobs)}), r)
	want := v.Status + "\n\n| | Check | What it checks |\n| --- | --- | --- |\n" +
		"| ✅ | [Rumblestrip version](https://x/0) | Which commit of Rumblestrip runs: the one this repository pins. |\n" +
		"| ❌ | [Tests](https://x/1) | Every test passes. |\n" +
		"| ➖ | [Spec](https://x/2) | Each built scenario passes. |\n" +
		"| ⏸️ | Architecture | Turned off by the owner: laid out by command |\n" +
		"\n### ❌ Tests\n\nIt wants: every test passes.\n"
	if err != nil || v.Summary != want {
		t.Errorf("summary, %v:\n%s\nwant:\n%s", err, v.Summary, want)
	}
}

// WHY: Check needs the version, gate and review jobs: a result missing,
// or one more, says the step reads them wrong, and judges nothing.
func TestCheckWantsTheResultsOfTheThreeJobsItNeeds(t *testing.T) {
	for _, needs := range [][]string{{"success", "success"}, {"success", "success", "success", "success"}, nil} {
		r := run()
		r.Needs = needs
		if v, err := ci.Judge(t.Context(), newGitHub(t, map[string]string{jobsPath: runJobs(t, green)}), r); err == nil {
			t.Errorf("needs %q: %+v, want an error", needs, v)
		}
	}
}

// WHY: GitHub lists a run's jobs a hundred at a time: a failing one on the
// second page fails the check. A failed read never stands for a pass.
func TestCheckReadsEveryPageOfJobsAndStopsWhenGitHubFails(t *testing.T) {
	var many strings.Builder
	for i := range 98 {
		fmt.Fprintf(&many, "success\tGate %d\thttps://x/%d\n", i, i)
	}
	gh := newGitHub(t, map[string]string{
		jobsPath: runJobs(t, many.String()),
		"GET repos/o/r/actions/runs/5/jobs?filter=latest&per_page=100&page=2": runJobs(t, "failure\tTests\thttps://x/t\n"),
	})
	if v, err := ci.Judge(t.Context(), gh, run()); err != nil || !strings.Contains(v.Failed, "Tests") {
		t.Errorf("a failure on the second page: %q, %v", v.Failed, err)
	}
	failing := newGitHub(t, map[string]string{})
	failing.status[jobsPath] = 502
	if v, err := ci.Judge(t.Context(), failing, run()); err == nil {
		t.Errorf("GitHub's 502: %+v, want an error", v)
	}
}
