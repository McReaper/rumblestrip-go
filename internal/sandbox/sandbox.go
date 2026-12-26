// Package sandbox runs a Rumblestrip candidate on the sandbox, a real app
// on Rumblestrip, before the owner tags it. Rumblestrip calls none of its
// reusable workflows (ADR 12): their conditions, outputs and permissions
// run on GitHub only there. It opens a pull request that moves the
// sandbox's callers to the candidate, waits for its run, and says what it
// saw and what is left for the owner.
package sandbox

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/initrepo"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
)

const (
	repo   = "McReaper/rumblestrip-sandbox"
	base   = "main"
	caller = ".github/workflows/rumblestrip.yml"
)

// Check is one run of a candidate on the sandbox, as whoever API acts as.
// Published says whether Rumblestrip's image has a tag, and Release names
// the release or pseudo-version of a commit. Pause waits between two looks
// at the run, Tries times at most.
type Check struct {
	API       ghapi.API
	Published func(ctx context.Context, tag string) (bool, error)
	Release   func(ctx context.Context, commit string) (string, error)
	Pause     func(time.Duration)
	Tries     int
}

// Report is what a check saw, line by line, and what it found wrong.
type Report struct {
	Seen     []string
	Problems []string
}

func (r *Report) saw(format string, args ...any) {
	r.Seen = append(r.Seen, fmt.Sprintf(format, args...))
}

func (r *Report) wrong(format string, args ...any) {
	r.Problems = append(r.Problems, fmt.Sprintf(format, args...))
}

// Run opens the pull request that moves the sandbox to commit, a full
// commit id, waits for its run and judges it. The error says why it
// couldn't; the report's problems say what the run showed wrong.
func (c Check) Run(ctx context.Context, commit string) (Report, error) {
	var r Report
	v, err := c.ready(ctx, commit)
	if err != nil {
		return r, err
	}
	r.saw("The candidate: %s (%s), on main, and its image is published.", v.Tag, v.Commit)
	pr, err := c.open(ctx, v)
	if err != nil {
		return r, err
	}
	r.saw("Opened %s: it moves %s to %s.", pr.url, strings.Join(pr.paths, ", "), v.Tag)
	run, err := c.await(ctx, pr.head)
	if err != nil {
		return r, err
	}
	r.saw("Its run: %s", run.URL)
	verdict, err := c.judge(ctx, pr, run)
	r.Seen, r.Problems = append(r.Seen, verdict.Seen...), verdict.Problems
	if err == nil && len(r.Problems) == 0 {
		r.saw("Left for the owner: approve and merge %s, then tag %s. GitHub refuses the approval of whoever opened the pull request (#126): if that is the owner, they merge it without one.", pr.url, v.Commit)
	}
	return r, err
}

// WHY: the gates run in the image ci.yml publishes for a commit of main,
// and for no other: a candidate off main, or before its image, can't run.
func (c Check) ready(ctx context.Context, commit string) (initrepo.Version, error) {
	var since struct {
		Status string `json:"status"`
	}
	if err := c.get(ctx, "repos/McReaper/rumblestrip-go/compare/"+base+"..."+commit, &since); err != nil {
		return initrepo.Version{}, err
	}
	if since.Status != "identical" && since.Status != "behind" {
		return initrepo.Version{}, fmt.Errorf("%.7s isn't on main (GitHub says it is %s of it): ci.yml publishes Rumblestrip's image for main's commits alone, so the owner merges it first", commit, since.Status)
	}
	published, err := c.Published(ctx, "sha-"+commit)
	switch {
	case err != nil:
		return initrepo.Version{}, fmt.Errorf("is Rumblestrip's image for %.7s published? %w", commit, err)
	case !published:
		return initrepo.Version{}, fmt.Errorf("ghcr.io/mcreaper/rumblestrip:sha-%s isn't published yet: wait for ci.yml's run on main to publish it, then run this again", commit)
	}
	tag, err := c.Release(ctx, commit)
	return initrepo.Version{Tag: tag, Commit: commit}, err
}

// WHY: the pull request is planned before anything is written, so a
// sandbox that can't move gets no branch. The check knows which callers
// move, and whether by their pin alone: that is the new Rumblestrip the
// sheet names, and a caller changed otherwise is any change to the CI.
type plan struct {
	v            initrepo.Version
	parent, tree string
	files        []map[string]string
	paths        []string
	pinOnly      map[string]bool
}

type pullRequest struct {
	plan
	url, head string
	number    int
}

// WHY: the callers move as rumblestrip init writes them at the candidate,
// for the owner and the updates bot the sandbox names, so the files gate
// judges what an app moving to it holds.
func (c Check) open(ctx context.Context, v initrepo.Version) (pullRequest, error) {
	var main struct {
		Commit struct {
			SHA    string `json:"sha"`
			Commit struct {
				Tree struct {
					SHA string `json:"sha"`
				} `json:"tree"`
			} `json:"commit"`
		} `json:"commit"`
	}
	if err := c.get(ctx, "branches/"+base, &main); err != nil {
		return pullRequest{}, err
	}
	p := plan{v: v, parent: main.Commit.SHA, tree: main.Commit.Commit.Tree.SHA, pinOnly: map[string]bool{}}
	yml, there, err := c.file(ctx, caller, p.parent)
	if err == nil && !there {
		err = errors.New("the sandbox has no " + caller + ", so it runs no Rumblestrip")
	}
	if err != nil {
		return pullRequest{}, err
	}
	want, err := initrepo.WorkflowsAt(yml, v)
	if err != nil {
		return pullRequest{}, fmt.Errorf("the sandbox's callers can't move to %s: %w", v.Tag, err)
	}
	if err := c.changes(ctx, &p, want); err != nil {
		return pullRequest{}, err
	}
	return c.push(ctx, p)
}

func (c Check) changes(ctx context.Context, p *plan, want []initrepo.File) error {
	for _, f := range want {
		old, there, err := c.file(ctx, f.Path, p.parent)
		if err != nil {
			return err
		}
		if bytes.Equal(old, f.Content) {
			continue
		}
		p.paths = append(p.paths, f.Path)
		p.pinOnly[f.Path] = there && initrepo.PinAlone(old, f.Content)
		p.files = append(p.files, map[string]string{"path": f.Path, "mode": "100644", "type": "blob", "content": string(f.Content)})
	}
	if len(p.files) == 0 {
		return errors.New("the sandbox's callers pin the candidate already: nothing moves")
	}
	return nil
}

// WHY: one commit holds every caller, as init writes them all at once.
// GitHub's API makes it for whoever runs the check, with no clone.
func (c Check) push(ctx context.Context, p plan) (pullRequest, error) {
	title, branch := "ci: Rumblestrip at "+p.v.Tag, "rumblestrip-candidate-"+p.v.Commit[:12]
	var tree, commit struct {
		SHA string `json:"sha"`
	}
	if err := c.do(ctx, call{http.MethodPost, "git/trees", map[string]any{"base_tree": p.tree, "tree": p.files}}, &tree); err != nil {
		return pullRequest{}, err
	}
	if err := c.do(ctx, call{http.MethodPost, "git/commits", map[string]any{"message": title, "tree": tree.SHA, "parents": []string{p.parent}}}, &commit); err != nil {
		return pullRequest{}, err
	}
	if err := c.do(ctx, call{http.MethodPost, "git/refs", map[string]string{"ref": "refs/heads/" + branch, "sha": commit.SHA}}, &struct{}{}); err != nil {
		return pullRequest{}, fmt.Errorf("the sandbox's branch %s: %w: a check of this candidate made it already; close its pull request and delete it, then run this again", branch, err)
	}
	var got struct {
		Number int    `json:"number"`
		URL    string `json:"html_url"`
	}
	body := fmt.Sprintf("Moves the sandbox to Rumblestrip %s (%s), the candidate for its next release, so its workflows run on GitHub before the owner tags it.\n\nThis pull request changes `.github/workflows/`, so the owner approves it and merges it.\n\nOpened by `go run ./cmd/rumblestrip-sandbox` in Rumblestrip's checkout.\n", p.v.Tag, p.v.Commit)
	err := c.do(ctx, call{http.MethodPost, "pulls", map[string]string{"title": title, "head": branch, "base": base, "body": body}}, &got)
	return pullRequest{plan: p, url: got.URL, head: commit.SHA, number: got.Number}, err
}

// WHY: a caller the sandbox lacks is one the candidate adds.
func (c Check) file(ctx context.Context, path, at string) ([]byte, bool, error) {
	var got struct {
		Content string `json:"content"`
	}
	err := c.get(ctx, "contents/"+path+"?ref="+at, &got)
	if e, ok := errors.AsType[*ghapi.HTTPError](err); ok && e.Status == http.StatusNotFound {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	data, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(got.Content, "\n", ""))
	return data, true, err
}

// WHY: a request's method, its path under the sandbox's unless it names
// another repository, and its body travel together, nil for none.
type call struct {
	method, path string
	body         any
}

func (c Check) get(ctx context.Context, path string, out any) error {
	return c.do(ctx, call{http.MethodGet, path, nil}, out)
}

func (c Check) do(ctx context.Context, k call, out any) error {
	r := ghapi.Request{Method: k.method, Path: k.path}
	if !strings.HasPrefix(r.Path, "repos/") {
		r.Path = "repos/" + repo + "/" + r.Path
	}
	if k.body != nil {
		data, err := json.Marshal(k.body)
		if err != nil {
			return err
		}
		r.Body = data
	}
	body, err := c.API.Call(ctx, r)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("GitHub's answer to %s %s: %w", r.Method, r.Path, err)
	}
	return nil
}
