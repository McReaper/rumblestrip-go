package sandbox

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/review"
)

// WHY: Check writes it on a pull request whose checks pass and that
// changes the CI, while the owner hasn't approved it. Merge doesn't run,
// as Rumblestrip's App may not merge it.
const wantStatus = "✅ Every check passes. **Waiting for you:** read what is below, approve the pull request, then merge it: it changes the CI, which Rumblestrip may not."

type job struct {
	Name       string `json:"name"`
	Conclusion string `json:"conclusion"`
	URL        string `json:"html_url"`
}

func (c Check) judge(ctx context.Context, r *Report, pr *pullRequest) error {
	if err := c.latestRun(ctx, r, pr); err != nil {
		return err
	}
	planned, err := c.planned(ctx, *pr)
	if err != nil {
		return err
	}
	var got struct {
		Jobs []job `json:"jobs"`
	}
	if err := c.get(ctx, fmt.Sprintf("actions/runs/%d/jobs?per_page=100", pr.run), &got); err != nil {
		return err
	}
	r.jobs(got.Jobs, planned)
	var comments []struct {
		Body string `json:"body"`
	}
	if err := c.get(ctx, fmt.Sprintf("issues/%d/comments?per_page=100", pr.number), &comments); err != nil {
		return err
	}
	for _, cm := range comments {
		if strings.HasPrefix(cm.Body, review.Marker) {
			r.sheet(cm.Body, *pr)
			return nil
		}
	}
	r.wrong("no review sheet on %s", pr.url)
	return nil
}

// WHY: GitHub lists the newest run first. Only a finished run of the pull
// request's head judges it.
func (c Check) latestRun(ctx context.Context, r *Report, pr *pullRequest) error {
	var got struct {
		Runs []struct {
			ID      int64  `json:"id"`
			Path    string `json:"path"`
			HeadSHA string `json:"head_sha"`
			Status  string `json:"status"`
			URL     string `json:"html_url"`
		} `json:"workflow_runs"`
	}
	if err := c.get(ctx, "actions/runs?event=pull_request&head_sha="+pr.head, &got); err != nil {
		return err
	}
	for _, run := range got.Runs {
		if run.Path != caller || run.HeadSHA != pr.head {
			continue
		}
		if run.Status != "completed" {
			break
		}
		pr.run = run.ID
		r.saw("Its run: %s", run.URL)
		return nil
	}
	return fmt.Errorf("no run of %s on %.7s has finished: run this again once it has", caller, pr.head)
}

var gateList = regexp.MustCompile(`(?s)\ball='([^']*)'`)

// WHY: the candidate's rumblestrip-check.yml lists the gates, and the
// gates.json of the pull request's base turns some off, as the workflow
// reads them. Each one left runs a job.
func (c Check) planned(ctx context.Context, pr pullRequest) (map[string]bool, error) {
	yml, _, err := c.file(ctx, home+"contents/.github/workflows/rumblestrip-check.yml?ref="+pr.to.commit)
	if err != nil {
		return nil, err
	}
	m := gateList.FindSubmatch(yml)
	if m == nil {
		return nil, fmt.Errorf("%.7s's rumblestrip-check.yml lists no gate (all='<id> <title>...')", pr.to.commit)
	}
	var gates struct {
		Off map[string]string `json:"off"`
	}
	data, there, err := c.file(ctx, "contents/.rumblestrip/gates.json?ref="+pr.base)
	if err == nil && there {
		err = json.Unmarshal(data, &gates)
	}
	if err != nil {
		return nil, fmt.Errorf("the sandbox's gates.json: %w", err)
	}
	planned := map[string]bool{"Rumblestrip version": true, "Review sheet": true, "Check": true}
	for l := range strings.Lines(string(m[1])) {
		id, title, _ := strings.Cut(strings.TrimSpace(l), " ")
		if _, off := gates.Off[id]; !off {
			planned[title] = true
		}
	}
	return planned, nil
}

// WHY: every job the candidate plans passes. Merge is there and skipped.
// A called job's name starts with the caller's, Pull request in init's.
func (r *Report) jobs(jobs []job, planned map[string]bool) {
	missing, passed, merge := maps.Clone(planned), 0, "absent"
	for _, j := range jobs {
		name := strings.TrimPrefix(j.Name, "Pull request / ")
		delete(missing, name)
		switch {
		case name == "Merge":
			merge = cmp.Or(j.Conclusion, "unfinished")
		case !planned[name]:
			r.wrong("%s ran, which the candidate doesn't plan: %s", name, j.URL)
		case j.Conclusion != "success":
			r.wrong("%s: %s, not success: %s", name, cmp.Or(j.Conclusion, "unfinished"), j.URL)
		default:
			passed++
		}
	}
	for _, name := range slices.Sorted(maps.Keys(missing)) {
		r.wrong("%s didn't run, though the candidate plans it", name)
	}
	r.saw("The jobs: %d of %d planned passed; Merge: %s.", passed, len(planned), merge)
	if merge != "skipped" {
		r.wrong("Merge is %s, not skipped: Rumblestrip's App may not merge a change to the CI", merge)
	}
}

// WHY: the sheet names the new Rumblestrip the owner approves, and Check's
// status asks them to approve and merge it.
func (r *Report) sheet(body string, pr pullRequest) {
	if strings.Contains(body, "\n- Rumblestrip moves to "+pr.to.version+" (") {
		r.saw("The review sheet: Rumblestrip moves to %s.", pr.to.version)
	} else {
		r.wrong("the review sheet doesn't say that Rumblestrip moves to %s", pr.to.version)
	}
	_, status, _ := strings.Cut(body, review.StatusStart)
	status, _, _ = strings.Cut(status, review.StatusEnd)
	r.saw("Check's status: %s", strings.TrimSpace(status))
	if strings.TrimSpace(status) != wantStatus {
		r.wrong("Check's status doesn't ask the owner to approve and merge it: it should say %q", wantStatus)
	}
}
