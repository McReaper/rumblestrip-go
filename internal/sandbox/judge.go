package sandbox

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/review"
)

// WHY: GitHub starts the run seconds after the pull request opens, and
// the gates take minutes.
const pause = 20 * time.Second

// WHY: Check writes it on a pull request whose checks pass and that
// changes the CI, while the owner hasn't approved it. Merge doesn't run,
// as Rumblestrip's App may not merge it.
const wantStatus = "✅ Every check passes. **Waiting for you:** read what is below, approve the pull request, then merge it: it changes the CI, which Rumblestrip may not."

type workflowRun struct {
	ID     int64  `json:"id"`
	Path   string `json:"path"`
	Status string `json:"status"`
	URL    string `json:"html_url"`
}

// WHY: GitHub lists a run seconds after the pull request opens; none
// finished yet is a run to wait for.
func (c Check) await(ctx context.Context, head string) (workflowRun, error) {
	for range c.Tries {
		var got struct {
			Runs []workflowRun `json:"workflow_runs"`
		}
		if err := c.get(ctx, "actions/runs?event=pull_request&head_sha="+head, &got); err != nil {
			return workflowRun{}, err
		}
		if i := slices.IndexFunc(got.Runs, func(r workflowRun) bool { return r.Path == caller && r.Status == "completed" }); i >= 0 {
			return got.Runs[i], nil
		}
		c.Pause(pause)
	}
	return workflowRun{}, fmt.Errorf("no run of %s on %.7s finished in %s: read the pull request's checks", caller, head, time.Duration(c.Tries)*pause)
}

type job struct {
	Name       string `json:"name"`
	Conclusion string `json:"conclusion"`
	URL        string `json:"html_url"`
}

func (c Check) judge(ctx context.Context, pr pullRequest, run workflowRun) (Report, error) {
	var r Report
	var got struct {
		Jobs []job `json:"jobs"`
	}
	if err := c.get(ctx, fmt.Sprintf("actions/runs/%d/jobs?per_page=100", run.ID), &got); err != nil {
		return r, err
	}
	r.jobs(got.Jobs)
	var comments []struct {
		Body string `json:"body"`
	}
	if err := c.get(ctx, fmt.Sprintf("issues/%d/comments?per_page=100", pr.number), &comments); err != nil {
		return r, err
	}
	for _, cm := range comments {
		if strings.HasPrefix(cm.Body, review.Marker) {
			r.sheet(cm.Body, pr)
			return r, nil
		}
	}
	r.wrong("no review sheet on %s", pr.url)
	return r, nil
}

// WHY: every gate passes, and so do the version's, the sheet's and Check's
// jobs. Merge alone doesn't run, on a change to the CI. GitHub names a
// called workflow's job after the caller's, Pull request in init's.
func (r *Report) jobs(jobs []job) {
	passed, check, merge := 0, false, "absent"
	for _, j := range jobs {
		switch name := strings.TrimPrefix(j.Name, "Pull request / "); {
		case name == "Merge":
			merge = cmp.Or(j.Conclusion, "unfinished")
		case j.Conclusion != "success":
			r.wrong("%s: %s, not success: %s", name, cmp.Or(j.Conclusion, "unfinished"), j.URL)
		default:
			passed++
			check = check || name == "Check"
		}
	}
	r.saw("The jobs: %d of %d passed; Merge: %s.", passed, len(jobs), merge)
	if merge != "skipped" && merge != "absent" {
		r.wrong("Merge ran (%s): Rumblestrip's App may not merge a change to the CI", merge)
	}
	if !check {
		r.wrong("Check didn't pass: the ruleset requires it")
	}
}

// WHY: the sheet lists each caller the pull request changes, under the
// new Rumblestrip when its pin alone moves.
func (r *Report) sheet(body string, pr pullRequest) {
	moves := ""
	for l := range strings.Lines(body) {
		if strings.HasPrefix(l, "- ") {
			r.saw("The review sheet: %s", strings.TrimSpace(l))
		}
		if strings.HasPrefix(l, "- Rumblestrip moves to "+pr.v.Tag+" (") {
			moves = l
		}
	}
	for _, p := range pr.paths {
		switch {
		case pr.pinOnly[p] && !strings.Contains(moves, "`"+p+"`"):
			r.wrong("the review sheet doesn't say that Rumblestrip moves to %s for %s", pr.v.Tag, p)
		case !strings.Contains(body, "`"+p+"`"):
			r.wrong("the review sheet doesn't list %s, which the pull request changes", p)
		}
	}
	_, status, _ := strings.Cut(body, review.StatusStart)
	status, _, _ = strings.Cut(status, review.StatusEnd)
	r.saw("Check's status: %s", strings.TrimSpace(status))
	if strings.TrimSpace(status) != wantStatus {
		r.wrong("Check's status doesn't ask the owner to approve and merge it: it should say %q", wantStatus)
	}
}
