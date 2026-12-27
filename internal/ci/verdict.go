package ci

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
	"github.com/McReaper/rumblestrip-go/internal/review"
)

// Run is a run of the merge check as Check reads it, once the jobs before
// it ended: its pull request, Number of Repo, owner/name, which goes into
// Base, and the repository's Default branch; ID, the run's; the results of
// the jobs Check needs; where the owner's approval stands; whether the
// change touches the CI; whether the repository gives an App to merge as;
// the gates the owner turned off; and Summary, the directory where each
// gate left its row of the run's summary, and its section when it failed.
type Run struct {
	Repo, Base, Default string
	Number              int
	ID                  int64
	Needs               []string
	Approval            review.State
	ChangesCI, HasApp   bool
	Off                 []Off
	Summary             string
}

// Verdict is Check's: its status line, which the comment and the run's
// summary open with; the summary; and what failed, empty when nothing
// did.
type Verdict struct {
	Status, Summary, Failed string
}

type job struct {
	Name       string `json:"name"`
	Conclusion string `json:"conclusion"`
	URL        string `json:"html_url"`
}

// Judge reads the run's jobs through api, and says whether every gate
// passed and what happens next. Check needs three jobs, the version's,
// the gates' and the review sheet's: Needs holds a result for each, or it
// judges nothing. An error from GitHub stops here, so it never stands for
// a check that passed.
func Judge(ctx context.Context, api ghapi.API, r Run) (Verdict, error) {
	if len(r.Needs) != 3 {
		return Verdict{}, fmt.Errorf("ci: Check needs the results of the version, gate and review jobs, 3, not %d: %q", len(r.Needs), r.Needs)
	}
	jobs, err := r.jobs(ctx, api)
	if err != nil {
		return Verdict{}, err
	}
	rows, sections, err := readSummary(r.Summary)
	if err != nil {
		return Verdict{}, err
	}
	v := r.verdict(jobs)
	v.Summary = v.Status + "\n\n" + table(jobs, rows, r.Off) + "\n" + sections
	return v, nil
}

// WHY: Check and Merge run after the jobs Check reads.
func (r Run) jobs(ctx context.Context, api ghapi.API) ([]job, error) {
	var all []job
	for n := 1; ; n++ {
		out, err := api.Call(ctx, ghapi.Request{Method: http.MethodGet, Path: fmt.Sprintf("repos/%s/actions/runs/%d/jobs?filter=latest&per_page=100&page=%d", r.Repo, r.ID, n)})
		if err != nil {
			return nil, fmt.Errorf("ci: the run's jobs: %w", err)
		}
		var page struct {
			Jobs []job `json:"jobs"`
		}
		if err := json.Unmarshal(out, &page); err != nil {
			return nil, fmt.Errorf("ci: the run's jobs: %w", err)
		}
		all = append(all, gates(page.Jobs)...)
		if len(page.Jobs) < 100 {
			return all, nil
		}
	}
}

// WHY: a called job's name starts with the caller job's, "Pull request /
// " in init's.
func gates(jobs []job) []job {
	var out []job
	for _, j := range jobs {
		if i := strings.LastIndex(j.Name, " / "); i >= 0 {
			j.Name = j.Name[i+len(" / "):]
		}
		if j.Name != "" && j.Name != "Check" && j.Name != "Merge" {
			out = append(out, j)
		}
	}
	return out
}

func (r Run) verdict(jobs []job) Verdict {
	var names, links []string
	for _, j := range jobs {
		if j.Conclusion != "success" && j.Conclusion != "skipped" {
			names, links = append(names, j.Name), append(links, "["+j.Name+"]("+j.URL+")")
		}
	}
	if len(names) > 0 {
		what, them := fmt.Sprintf("%d checks fail", len(names)), "them"
		if len(names) == 1 {
			what, them = "1 check fails", "it"
		}
		status := "❌ " + what + ": " + strings.Join(links, ", ") + ". The agent fixes " + them + "; the checks run again on its next push."
		if r.Approval == review.Waiting {
			status += " Meanwhile, what is yours to approve is below."
		}
		return Verdict{Status: status, Failed: what + ": " + strings.Join(names, ", ")}
	}
	if slices.ContainsFunc(r.Needs, func(n string) bool { return n != "success" }) {
		return Verdict{Status: "❌ A job of Rumblestrip did not finish: re-run the failed jobs. That is Rumblestrip's or the runner's fault, not the change's.", Failed: "a job of Rumblestrip did not finish"}
	}
	return Verdict{Status: "✅ Every check passes" + r.next()}
}

// WHY: a change to the CI is the owner's to merge, as Rumblestrip's App
// may not change it. Merge would stop on "No App to merge as", and can't
// say so in the comment.
func (r Run) next() string {
	waiting := r.Approval == review.Waiting
	switch {
	case r.ChangesCI && waiting:
		return ". **Waiting for you:** read what is below, approve the pull request, then merge it: it changes the CI, which Rumblestrip may not."
	case r.ChangesCI:
		return ", and you approved it. **Waiting for you:** merge it: it changes the CI, which Rumblestrip may not."
	case !r.HasApp && r.Base == r.Default:
		return ". ❌ **No App to merge as:** the repository gives Rumblestrip none. Run `rumblestrip init` again in its clone."
	case waiting:
		return ". **Waiting for you:** read what is below, then approve the pull request; Rumblestrip merges it then."
	case r.Base != r.Default:
		return ". It merges once the pull request below it in the stack has."
	}
	return ". Rumblestrip merges it now."
}

// WHY: each gate's job leaves a .row file, "<title>\t<what it checks>",
// and a .md file, its section, when it failed; none when the gate didn't
// run. The jobs that run no gate say what they do here.
func readSummary(dir string) (map[string]string, string, error) {
	rows := map[string]string{
		"Rumblestrip version": "Which commit of Rumblestrip runs: the one this repository pins.",
		"Review sheet":        "Rumblestrip's comment, the label, and your approval status.",
	}
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return rows, "", nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("ci: the gates' summary: %w", err)
	}
	sections, err := summaryFiles(root, rows)
	if err = errors.Join(err, root.Close()); err != nil {
		return nil, "", fmt.Errorf("ci: the gates' summary: %w", err)
	}
	return rows, sections, nil
}

func summaryFiles(root *os.Root, rows map[string]string) (string, error) {
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return "", err
	}
	var sections strings.Builder
	for _, e := range entries {
		data, err := root.ReadFile(e.Name())
		if err != nil {
			return "", err
		}
		if path.Ext(e.Name()) == ".md" {
			sections.Write(data)
		}
		if title, what, ok := strings.Cut(strings.TrimSpace(string(data)), "\t"); ok && path.Ext(e.Name()) == ".row" {
			rows[title] = what
		}
	}
	return sections.String(), nil
}

func table(jobs []job, rows map[string]string, off []Off) string {
	var b strings.Builder
	b.WriteString("| | Check | What it checks |\n| --- | --- | --- |\n")
	for _, j := range jobs {
		icon := "❌"
		switch j.Conclusion {
		case "success":
			icon = "✅"
		case "skipped":
			icon = "➖"
		}
		fmt.Fprintf(&b, "| %s | [%s](%s) | %s |\n", icon, j.Name, j.URL, rows[j.Name])
	}
	for _, o := range off {
		fmt.Fprintf(&b, "| ⏸️ | %s | Turned off by the owner: %s |\n", o.Title, o.Why)
	}
	return b.String()
}
