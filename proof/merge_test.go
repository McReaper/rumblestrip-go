package proof_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/initrepo"
)

// WHY: a pull request of a stack takes no auto-merge, and GitHub rebases
// the next one onto the default branch only once the one below merged: the
// Rumblestrip's merge job merges through the asynchronous merge, and says why when
// the ruleset refuses. The commit is the pull request's title and
// description, with the owner as co-author and Rumblestrip's release, never
// the agent's commits' messages. Rumblestrip's comment says where it went:
// the merge commit, which only the default API version gives. Only
// GitHub's answer says the merge happened: one it gives no uuid of fails
// Merge, never passes for "already merged or queued". The step runs the
// rumblestrip built here.
func TestTheMergeJobMergesThroughTheAsynchronousMergeAndSaysWhyGitHubRefused(t *testing.T) {
	for _, c := range []struct {
		name, state, result string
		code                int
		merges              bool
		says, status        string
	}{
		{"green", "open false h1", "merged", 0, true, "merged", "✅ Merged into `main` as m1. Next in the stack: #9."},
		{"refused", "open false h1", "failed Repository rule violations found", 1, true, "::error title=GitHub refused the merge::Repository rule violations found", "❌ GitHub refused the merge: Repository rule violations found"},
		{"no uuid", "open false h1", "no uuid", 1, true, "::error title=GitHub gave no merge to follow::", "❌ GitHub gave no merge to follow: re-run the Merge job."},
		{"merged by an earlier run", "closed true h1", "", 0, false, "already merged", ""},
		{"pushed to since", "open false h2", "", 0, false, "its own run merges it", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			gh := mergeGitHub(t, c.state, c.result)
			out, code, log := mergeStep(t, gh, "RELEASE=v0.2.8")
			if code != c.code || !strings.Contains(out, c.says) {
				t.Errorf("exit %d, want %d; output lacks %q:\n%s", code, c.code, c.says, out)
			}
			if merged := strings.Contains(log, " --method PUT repos/o/r/pulls/7/merge-async "); merged != c.merges {
				t.Errorf("merged %v, want %v:\n%s", merged, c.merges, log)
			}
			if !c.merges {
				return
			}
			wantMessage := "Why it changes.\n\nCo-authored-by: octo <1+octo@users.noreply.github.com>\nBuilt-with: Rumblestrip v0.2.8 <https://github.com/McReaper/rumblestrip-go>"
			for _, f := range []struct{ name, got, want string }{
				{"title", gh.field(t, "commit_title"), "feat(notes): a short title is refused (#7)"},
				{"message", gh.field(t, "commit_message"), wantMessage},
				{"status", statusLine(t, gh), c.status},
			} {
				if f.got != f.want {
					t.Errorf("%s = %q, want %q", f.name, f.got, f.want)
				}
			}
		})
	}
}

// WHY: the Merge step, with the rumblestrip built here, on pull request #7
// at h1, for octo. It returns what the step printed, its exit code, and
// the calls it made.
func mergeStep(t *testing.T, gh github, env ...string) (string, int, string) {
	t.Helper()
	script := stepRun(t, checkWorkflow, "Merge")
	env = append([]string{"PR=7", "HEAD=h1", "OWNER=octo", "DEFAULT=main", "RUMBLESTRIP=" + built(t, "rumblestrip")}, env...)
	return runStep(t, script.with(`rumblestrip() { "$RUMBLESTRIP" "$@"; }`+"\n", gh), env...)
}

// WHY: the status line the step last wrote in Rumblestrip's comment.
func statusLine(t *testing.T, gh github) string {
	t.Helper()
	_, status, _ := strings.Cut(gh.field(t, "body"), "<!-- rumblestrip status -->\n")
	status, _, _ = strings.Cut(status, "\n<!-- /rumblestrip status -->")
	return status
}

// WHY: pull request #7 as GitHub gives it, its state, whether it merged and
// its head given as "open false h1", its description ending with
// Rumblestrip's line; the 2026-03-10 API version gives no merge commit. Its
// asynchronous merge ends with result, its status then GitHub's message,
// or GitHub gives "no uuid" of it. Rumblestrip's comment is there.
func mergeGitHub(t *testing.T, state, result string) github {
	t.Helper()
	f := strings.Fields(state)
	pull := map[string]any{
		"number": 7, "state": f[0], "merged": f[1] == "true", "head": map[string]string{"ref": "feat/x", "sha": f[2]}, "base": map[string]string{"ref": "main"},
		"title": "feat(notes): a short title is refused", "body": "Why it changes.\r\n\r\n\U0001F9F0 Built with [Rumblestrip](https://github.com/McReaper/rumblestrip-go)\n",
	}
	versioned := jsonOf(t, pull)
	pull["merge_commit_sha"] = "m1"
	status, message, _ := strings.Cut(result, " ")
	merge := map[string]any{"status": status, "details": map[string]string{}}
	if message != "" {
		merge["details"] = map[string]string{"message": message}
	}
	started := `{"status": "queued", "details": {"uuid": "u1"}}`
	if result == "no uuid" {
		started = `{"status": "queued", "details": {}}`
	}
	sheet := "<!-- rumblestrip -->\n<!-- rumblestrip status -->\n✅ Every check passes. Rumblestrip merges it now.\n<!-- /rumblestrip status -->\n"
	return fakeGitHub(t,
		route{"GET repos/o/r/pulls/7 2026-03-10", []string{versioned}},
		route{"GET repos/o/r/pulls/7", []string{jsonOf(t, pull)}},
		route{"GET users/octo 2026-03-10", []string{`{"login": "octo", "id": 1, "type": "User"}`}},
		route{"GET repos/o/r/pulls?state=open&base=feat%2Fx 2026-03-10", []string{`[{"number": 9, "state": "open", "base": {"ref": "feat/x"}}]`}},
		route{"PUT repos/o/r/pulls/7/merge-async 2026-03-10", []string{started}},
		route{"GET repos/o/r/pulls/7/merge-async/u1 2026-03-10", []string{jsonOf(t, merge)}},
		route{"GET repos/o/r/issues/7/comments?*", []string{jsonOf(t, []map[string]any{{"id": 42, "body": sheet}})}},
		route{"PATCH repos/o/r/issues/comments/42", []string{`{"id": 42, "html_url": "https://x/c42"}`}},
		route{"GET repos/o/r/rules/branches/main", []string{`[{"type": "pull_request", "ruleset_id": 1}]`}},
	)
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// WHY: the merge commit names the Rumblestrip that merged it. When the
// review sheet's job named no release, Merge stops and says why, rather
// than write a trailer that names none.
func TestTheMergeJobStopsWhenRumblestripNamedNoRelease(t *testing.T) {
	gh := mergeGitHub(t, "open false h1", "")
	out, code, log := mergeStep(t, gh, "RELEASE=")
	if code != 1 || strings.Contains(log, "merge-async") || !strings.Contains(out, "::error title=Rumblestrip named no release::") {
		t.Errorf("exit %d, want 1, no merge and the reason:\n%s\n%s", code, out, log)
	}
	if got, want := statusLine(t, gh), "❌ Rumblestrip named no release for the merge commit: its image records no commit."; got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
}

// WHY: GitHub moves a pull request onto the default branch once the one
// below it merged only when both are a stack; outside one it stays on a
// merged branch and never merges. The check says so, with the command,
// in the log and the run's summary. The stack is as the 2026-03-10 API
// version gives it, recorded on the sandbox. The step's rumblestrip waits
// for no stack here.
func TestAPullRequestOnAnotherBranchIsInAStackOrTheCheckSaysHow(t *testing.T) {
	script := stepRun(t, checkWorkflow, "Is a pull request on another branch than the default one in a stack?")
	fake := `rumblestrip() { "$RUMBLESTRIP" "$@" --wait 0s; }` + "\n"
	pull := `{"number": 9, "state": "open", "base": {"ref": "spec/x"}, "head": {"ref": "feat/x"}`
	stacked := pull + `, "stack": {"base": {"ref": "main", "sha": "4a4b22ea4340440f66df2c0b1a70eb0049833240"}, "id": 4228955, "number": 20, "position": 2, "size": 3}}`
	in := fakeGitHub(t, route{"GET repos/o/r/pulls/9 2026-03-10", []string{stacked}})
	out, code, _ := runStep(t, script.with(fake, in), "PR=9", "BASE_PR=spec/x", "HEAD_REF=feat/x", "RUMBLESTRIP="+built(t, "rumblestrip"))
	if code != 0 || !strings.Contains(out, "in stack 20") {
		t.Errorf("in a stack: exit %d\n%s", code, out)
	}
	summary := filepath.Join(t.TempDir(), "summary.md")
	alone := fakeGitHub(t, route{"GET repos/o/r/pulls/9 2026-03-10", []string{pull + "}"}})
	out, code, _ = runStep(t, script.with(fake, alone), "PR=9", "BASE_PR=spec/x", "HEAD_REF=feat/x", "RUMBLESTRIP="+built(t, "rumblestrip"), "GITHUB_STEP_SUMMARY="+summary)
	if code != 1 || !strings.Contains(out, "::error title=Not in a stack::pull request #9 is on spec/x but in no stack: run gh stack link spec/x feat/x, naming first every pull request of the stack spec/x is in") {
		t.Errorf("in no stack: exit %d\n%s", code, out)
	}
	if got := readFile(t, summary); !strings.HasPrefix(got, "### ❌ Not in a stack\n\nThis pull request goes into `spec/x`") {
		t.Errorf("in no stack, the summary:\n%s", got)
	}
}

// WHY: CI's commands refuse a flag they need left empty, or a number left
// at zero, before any call to GitHub; a branch named 0 is a name.
func TestCICommandsSayWhichFlagNamesNothing(t *testing.T) {
	out, code := runRumblestrip(t, t.TempDir(), "ci", "stack", "--repo", "o/r", "--pr", "0", "--base", "0", "--head", "", "--step-summary", "s.md")
	if code != 1 || !strings.Contains(out, "rumblestrip ci stack: name --pr, --head\n") {
		t.Errorf("exit %d, want it to name --pr and --head alone:\n%s", code, out)
	}
}

// WHY: after a merge by the workflow's own token GitHub deletes no branch,
// and moves a stack's next pull request onto the default branch without
// rebasing it or running its check: the merge job merges as an App, and
// says how to give it one rather than merging as the workflow.
func TestTheMergeJobMergesAsTheRepositorysAppOrSaysHowToGiveItOne(t *testing.T) {
	script := stepRun(t, checkWorkflow, "Has the repository an App to merge as?")
	if out, code, _ := runStep(t, script, "HAS_APP=true"); code != 0 {
		t.Errorf("with an App: exit %d\n%s", code, out)
	}
	out, code, _ := runStep(t, script, "HAS_APP=false")
	if code != 1 || !strings.Contains(out, "rumblestrip init github --repo o/r") {
		t.Errorf("with no App: exit %d, want 1 and the command\n%s", code, out)
	}
	merge := jobs(t, "../.github/workflows/rumblestrip-check.yml")["merge"]
	for _, want := range []string{
		"    permissions: {}\n",
		"uses: actions/create-github-app-token@",
		"client-id: ${{ secrets.RUMBLESTRIP_APP_CLIENT_ID }}\n",
		"private-key: ${{ secrets.RUMBLESTRIP_APP_KEY }}\n",
		"GH_TOKEN: ${{ steps.app.outputs.token }}\n",
	} {
		if !strings.Contains(merge, want) {
			t.Errorf("rumblestrip-check.yml's merge job lacks %q", want)
		}
	}
	if strings.Contains(merge, "github.token") {
		t.Errorf("rumblestrip-check.yml's merge job uses the workflow's own token")
	}
	dir := t.TempDir()
	fs, err := initrepo.Files(initrepo.Options{Version: initrepo.Version{Tag: "v0.2.0", Commit: strings.Repeat("ab", 20)}, Owner: "octo", OwnerEmail: "1+octo@users.noreply.github.com", UpdatesBot: "octo-updates[bot]"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := initrepo.Write(dir, fs); err != nil {
		t.Fatal(err)
	}
	rumblestrip := jobs(t, filepath.Join(dir, ".github", "workflows", "rumblestrip.yml"))["pr"]
	for _, want := range []string{
		"      RUMBLESTRIP_APP_CLIENT_ID: ${{ secrets.RUMBLESTRIP_APP_CLIENT_ID }}\n",
		"      RUMBLESTRIP_APP_KEY: ${{ secrets.RUMBLESTRIP_APP_KEY }}\n",
	} {
		if !strings.Contains(rumblestrip, want) {
			t.Errorf("rumblestrip.yml's rumblestrip job does not pass %q", strings.TrimSpace(want))
		}
	}
	if strings.Contains(rumblestrip, "inherit") || strings.Contains(rumblestrip, "contents: write") {
		t.Errorf("rumblestrip.yml's rumblestrip job passes every secret or lets the workflow write the code:\n%s", rumblestrip)
	}
}

// WHY: the owner's approval status is the review sheet's job's to post,
// and Check and Merge run after it: the approval re-runs that job, in the
// newest run of the head that has one, once the run finished; and nothing
// when the status already says approved. An edit to the description
// starts a run whose jobs all skip (#156): it's passed over. An approval
// of an older commit re-runs the head's sheet, which that commit's files
// may cover. Once a push moves the pull request on, before the re-run or
// while the run finishes, nothing re-runs: the new head's run judges it.
func TestAnApprovalReRunsTheReviewSheetOfTheHeadsRun(t *testing.T) {
	for _, c := range []approvalRerun{
		{"pending", "h1", "h1", "pending", "11", "run watch 11 --repo o/r\nrun rerun --job 101 --repo o/r", 0},
		{"after an edit", "h1", "h1", "pending", "12 11", "run watch 12 --repo o/r\nrun watch 11 --repo o/r\nrun rerun --job 101 --repo o/r", 0},
		{"approved", "h1", "h1", "success", "11", "", 0},
		{"no review sheet", "h1", "h1", "pending", "12", "run watch 12 --repo o/r", 1},
		{"an approval of an older commit", "h0", "h1", "pending", "11", "run watch 11 --repo o/r\nrun rerun --job 101 --repo o/r", 0},
		{"a push since the approval", "h1", "h2", "pending", "11", "", 0},
		{"a push while the run finishes", "h1", "h1 h2", "pending", "11", "run watch 11 --repo o/r", 0},
	} {
		out, code, log := c.run(t)
		if got := strings.Join(gestures(log), "\n"); got != c.want || code != c.code {
			t.Errorf("%s: exit %d, gestures %q, want %q\n%s", c.name, code, got, c.want, out)
		}
		if listed := strings.Contains(log, `select(.path == ".github/workflows/rumblestrip.yml")`); listed != (c.state == "pending" && c.heads != "h2") {
			t.Errorf("%s: listed rumblestrip.yml's runs %v:\n%s", c.name, listed, log)
		}
	}
}

// WHY: an approval as GitHub delivers it: the commit reviewed, the event's
// head h1, and the pull request's heads as the step reads them, one a
// read; the approval status, the ids of h1's runs of rumblestrip.yml,
// newest first, and what the step must do.
type approvalRerun struct {
	name, reviewed, heads, state, runs, want string
	code                                     int
}

// WHY: the step gets only what its env reads from the event.
func (c approvalRerun) run(t *testing.T) (string, int, string) {
	t.Helper()
	step := stepRun(t, "../.github/workflows/rumblestrip-approval.yml", "Re-run the review sheet of the pull request's head")
	env := step.from(t, map[string]string{
		"github.token": "x", "github.repository": "o/r", "github.event.pull_request.number": "7", "github.event.pull_request.head.sha": "h1",
		"github.event.review.commit_id": c.reviewed, "inputs.workflow": ".github/workflows/rumblestrip.yml",
	})
	return runStep(t, step.with("", c.github(t)), env...)
}

// WHY: GitHub's answers, in the shape it gives them on the sandbox: the
// pull request's head at each read, h1's statuses, its runs, ci.yml's
// among them, and their jobs. Run 11 has the review sheet; run 12, of an
// edit, has only the caller's job, skipped.
func (c approvalRerun) github(t *testing.T) github {
	t.Helper()
	var heads []string
	for sha := range strings.FieldsSeq(c.heads) {
		heads = append(heads, fmt.Sprintf(`{"sha": %q, "state": "pending", "statuses": []}`, sha))
	}
	runs := []string{`{"id": 13, "name": "ci", "path": ".github/workflows/ci.yml", "status": "completed", "conclusion": "success", "event": "pull_request", "head_sha": "h1"}`}
	for id := range strings.FieldsSeq(c.runs) {
		runs = append(runs, `{"id": `+id+`, "name": "Rumblestrip", "path": ".github/workflows/rumblestrip.yml", "status": "completed", "conclusion": "success", "event": "pull_request", "head_sha": "h1"}`)
	}
	statuses := fmt.Sprintf(`{"sha": "h1", "state": %q, "statuses": [{"context": "ci", "state": "success"}, {"context": "Rumblestrip / Owner approval", "state": %q}]}`, c.state, c.state)
	return fakeGitHub(t,
		route{"GET repos/o/r/commits/pull/7/head/status", heads},
		route{"GET repos/o/r/commits/h1/status", []string{statuses}},
		route{"GET repos/o/r/actions/runs?head_sha=h1&event=pull_request", []string{fmt.Sprintf(`{"total_count": %d, "workflow_runs": [%s]}`, len(runs), strings.Join(runs, ", "))}},
		route{"GET repos/o/r/actions/runs/11/jobs?filter=latest", []string{`{"total_count": 2, "jobs": [{"id": 100, "name": "Pull request / Rumblestrip version"}, {"id": 101, "name": "Pull request / Review sheet"}]}`}},
		route{"GET repos/o/r/actions/runs/12/jobs?filter=latest", []string{`{"total_count": 1, "jobs": [{"id": 120, "name": "Pull request", "status": "completed", "conclusion": "skipped"}]}`}},
	)
}

// WHY: Check is the owner's line in the checks list and the comment's
// status: it names the gates that failed, with their jobs, and says what
// happens next; with every gate green, it passes. Its summary is the run's
// one: the table of every check, then each failing gate's section. The
// step runs the rumblestrip built here.
func TestTheCheckJobNamesTheGatesThatFailedAndSaysWhatComesNext(t *testing.T) {
	green := "success\tRumblestrip version\thttps://x/0\nsuccess\tTests\thttps://x/1\nsuccess\tSpec\thttps://x/2\n"
	for _, c := range []struct {
		name, jobs, needs, approval, base string
		code                              int
		status                            string
	}{
		{"green", green, "success success success", "none", "main", 0, "✅ Every check passes. Rumblestrip merges it now."},
		{"stacked", green, "success success success", "none", "spec/x", 0, "✅ Every check passes. It merges once the pull request below it in the stack has."},
		{
			"two fail", "success\tRumblestrip version\thttps://x/0\nfailure\tTests\thttps://x/1\ncancelled\tSpec\thttps://x/2\n", "success failure success", "waiting", "main", 1,
			"❌ 2 checks fail: [Tests](https://x/1), [Spec](https://x/2). The agent fixes them; the checks run again on its next push. Meanwhile, what is yours to approve is below.",
		},
		{
			"a job before failed unseen", green, "success success failure", "", "main", 1,
			"❌ A job of Rumblestrip did not finish: re-run the failed jobs. That is Rumblestrip's or the runner's fault, not the change's.",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			tmp := t.TempDir()
			section := "### ❌ Tests\n\nIt wants: every test passes.\n"
			files := map[string]string{"go-test.row": "Tests\tEvery test passes.\n", "spec.row": "Spec\tEach built scenario passes.\n"}
			if c.code == 1 {
				files["go-test.md"] = section
			}
			if err := os.MkdirAll(filepath.Join(tmp, "rumblestrip-summary"), 0o750); err != nil {
				t.Fatal(err)
			}
			for name, content := range files {
				if err := os.WriteFile(filepath.Join(tmp, "rumblestrip-summary", name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			out, code, gh := checkStep(t, c.jobs, "NEEDS="+c.needs, "APPROVAL="+c.approval, "BASE="+c.base,
				`OFF=[{"title":"Architecture","why":"laid out by command"}]`, "RUNNER_TEMP="+tmp, "GITHUB_STEP_SUMMARY="+filepath.Join(tmp, "summary.md"))
			if code != c.code {
				t.Errorf("exit %d, want %d\n%s", code, c.code, out)
			}
			if got := gh.field(t, "body"); !strings.Contains(got, "<!-- rumblestrip status -->\n"+c.status+"\n<!-- /rumblestrip status -->") {
				t.Errorf("the comment = %q, want its status %q", got, c.status)
			}
			summary := readFile(t, filepath.Join(tmp, "summary.md"))
			if !strings.HasPrefix(summary, c.status+"\n") || strings.Contains(summary, section) != (c.code == 1) {
				t.Errorf("summary:\n%s", summary)
			}
			for _, row := range []string{
				"| ✅ | [Rumblestrip version](https://x/0) | Which commit of Rumblestrip runs: the one this repository pins. |\n",
				"| [Tests](https://x/1) | Every test passes. |\n",
				"| [Spec](https://x/2) | Each built scenario passes. |\n",
				"| ⏸️ | Architecture | Turned off by the owner: laid out by command |\n",
			} {
				if !strings.Contains(summary, row) {
					t.Errorf("the summary's table lacks %q:\n%s", row, summary)
				}
			}
		})
	}
}

// WHY: Check's step, with the rumblestrip built here, on run 5 of pull
// request #7, whose jobs are "conclusion\tname\turl" lines, and whose
// Rumblestrip comment, there already, takes the status line. It returns
// what the step printed, its exit code, and GitHub as it saw the step.
func checkStep(t *testing.T, jobLines string, env ...string) (string, int, github) {
	t.Helper()
	gh := runJobs(t, jobLines)
	script := stepRun(t, checkWorkflow, "Did every gate pass?")
	tmp := t.TempDir()
	env = append([]string{"PR=7", "RUN=5", "DEFAULT=main", "HAS_APP=true", "RUNNER_TEMP=" + tmp, "GITHUB_STEP_SUMMARY=" + filepath.Join(tmp, "summary.md"), "RUMBLESTRIP=" + built(t, "rumblestrip")}, env...)
	out, code, _ := runStep(t, script.with(`rumblestrip() { "$RUMBLESTRIP" "$@"; }`+"\n", gh), env...)
	return out, code, gh
}

// WHY: the run's jobs as GitHub lists them, from "conclusion\tname\turl"
// lines: each under the caller's job, beside Check, the job that reads
// them, still running; and the pull request's comments, Rumblestrip's
// among them.
func runJobs(t *testing.T, lines string) github {
	t.Helper()
	jobs := []map[string]any{{"id": 1, "name": "Pull request / Check", "status": "in_progress", "conclusion": nil, "html_url": "https://x/check"}}
	for line := range strings.Lines(lines) {
		f := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		jobs = append(jobs, map[string]any{"id": len(jobs) + 1, "name": "Pull request / " + f[1], "status": "completed", "conclusion": f[0], "html_url": f[2]})
	}
	sheet := "<!-- rumblestrip -->\n<!-- rumblestrip status -->\n⏳ The checks are running.\n<!-- /rumblestrip status -->\n\n## For you\n"
	return fakeGitHub(t,
		route{"GET repos/o/r/actions/runs/5/jobs?filter=latest&per_page=100&page=1", []string{jsonOf(t, map[string]any{"total_count": len(jobs), "jobs": jobs})}},
		route{"GET repos/o/r/issues/7/comments?*", []string{jsonOf(t, []map[string]any{{"id": 42, "body": sheet}})}},
		route{"PATCH repos/o/r/issues/comments/42", []string{`{"id": 42, "html_url": "https://x/c42"}`}},
	)
}

func gestures(log string) []string {
	var out []string
	for line := range strings.Lines(log) {
		line = strings.TrimPrefix(strings.TrimSpace(line), "gh ")
		if strings.Contains(line, " -X PUT ") || strings.HasPrefix(line, "run ") {
			out = append(out, line)
		}
	}
	return out
}

// WHY: a change to the workflows, Rumblestrip's pin say, is the owner's to
// merge, as Rumblestrip's App may not change the CI: Check tells them so,
// before and after their approval, and Merge doesn't try.
func TestAChangeToTheCIIsTheOwnersToMerge(t *testing.T) {
	for approval, want := range map[string]string{
		"waiting":  "✅ Every check passes. **Waiting for you:** read what is below, approve the pull request, then merge it: it changes the CI, which Rumblestrip may not.",
		"approved": "✅ Every check passes, and you approved it. **Waiting for you:** merge it: it changes the CI, which Rumblestrip may not.",
	} {
		out, code, gh := checkStep(t, "", "NEEDS=success success success", "APPROVAL="+approval, "CHANGES_CI=true", "BASE=main", "OFF=[]")
		if got := gh.field(t, "body"); code != 0 || !strings.Contains(got, "\n"+want+"\n") {
			t.Errorf("%s: exit %d, comment %q, want its status %q\n%s", approval, code, got, want, out)
		}
	}
	if merge := jobs(t, "../.github/workflows/rumblestrip-check.yml")["merge"]; !strings.Contains(merge, "needs.version.outputs.ci != 'true'") {
		t.Errorf("Merge runs on a change to the CI:\n%s", merge)
	}
}

// WHY: with no App's secrets, Merge stops on "No App to merge as" and can't
// rewrite the comment, so Check says it, as the guide reads it, rather than
// "Rumblestrip merges it now" (#129). A job before Check that failed gives
// no outputs: Check says so, and reads them as none.
func TestCheckSaysWhenTheRepositoryGivesNoAppToMergeAs(t *testing.T) {
	for hasApp, want := range map[string]string{
		"false": "✅ Every check passes. ❌ **No App to merge as:** the repository gives Rumblestrip none. Run `rumblestrip init` again in its clone.",
		"true":  "✅ Every check passes. Rumblestrip merges it now.",
	} {
		out, code, gh := checkStep(t, "", "NEEDS=success success success", "APPROVAL=none", "HAS_APP="+hasApp, "BASE=main", "OFF=[]")
		if got := gh.field(t, "body"); code != 0 || !strings.Contains(got, "\n"+want+"\n") {
			t.Errorf("an App %s: exit %d, comment %q, want its status %q\n%s", hasApp, code, got, want, out)
		}
	}
	if out, code, gh := checkStep(t, "", "NEEDS=failure success success", "BASE=main"); code != 1 || !strings.Contains(gh.field(t, "body"), "A job of Rumblestrip did not finish") {
		t.Errorf("with no outputs from the version job: exit %d\n%s", code, out)
	}
	if !strings.Contains(readFile(t, "../docs/guide.md"), `**"No App to merge as"**`) {
		t.Error("the guide no longer explains the comment's \"No App to merge as\"")
	}
}
