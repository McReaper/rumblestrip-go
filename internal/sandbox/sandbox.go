// Package sandbox judges the sandbox's pull request that moves it to a
// Rumblestrip candidate. Rumblestrip calls none of its reusable workflows
// (ADR 12), so they run on GitHub only there.
package sandbox

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/initrepo"
	"github.com/McReaper/rumblestrip-go/internal/pin"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
)

const (
	repo   = "McReaper/rumblestrip-sandbox"
	home   = "repos/" + pin.Repository + "/"
	caller = ".github/workflows/rumblestrip.yml"
)

// Check judges sandbox pull requests as whoever API acts as. Published
// says whether Rumblestrip's image has a tag. At names the commit the
// judge runs at, which must be the candidate's.
type Check struct {
	API       ghapi.API
	Published func(ctx context.Context, tag string) (bool, error)
	At        func(ctx context.Context) (string, error)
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

type pullRequest struct {
	number          int
	url, head, base string
	to              pin.Version
	run             int64
}

// Run judges the sandbox's pull request number at its head. The error
// says why it couldn't, the report's problems what the run showed wrong.
func (c Check) Run(ctx context.Context, number int) (Report, error) {
	var r Report
	pr, err := c.pull(ctx, number)
	if err != nil {
		return r, err
	}
	r.saw("The pull request: %s, at %.7s, moves Rumblestrip to %s (%s).", pr.url, pr.head, pr.to.Tag, pr.to.Commit)
	if err := c.atCandidate(ctx, pr.to.Commit); err != nil {
		return r, err
	}
	if err := c.ready(ctx, pr.to.Commit); err != nil {
		return r, err
	}
	current, err := c.newer(ctx, pr.to.Commit)
	if err != nil {
		return r, err
	}
	r.saw("The candidate: on main, its image published, and newer than %.7s, the sandbox's pin.", current)
	if err := c.judge(ctx, &r, &pr); err != nil {
		return r, err
	}
	if len(r.Problems) == 0 {
		r.saw("Left for the owner: approve and merge %s, then tag %s. GitHub refuses the approval of whoever opened the pull request (#126): if that is the owner, they merge it without one.", pr.url, pr.to.Commit)
	}
	return r, nil
}

// WHY: the judge plans the gates from its own code, so it judges only from
// the candidate's commit: a clone ahead of it or behind it would plan
// another list.
func (c Check) atCandidate(ctx context.Context, commit string) error {
	at, err := c.At(ctx)
	if err != nil {
		return fmt.Errorf("the commit this clone is at: %w", err)
	}
	if at != commit {
		return fmt.Errorf("this clone is at %.7s, not at %.7s, the candidate: run git checkout %s here, then this again", at, commit, commit)
	}
	return nil
}

func (c Check) pull(ctx context.Context, number int) (pullRequest, error) {
	var got struct {
		URL  string `json:"html_url"`
		Head struct {
			SHA string `json:"sha"`
		} `json:"head"`
		Base struct {
			SHA string `json:"sha"`
		} `json:"base"`
	}
	if err := c.get(ctx, fmt.Sprintf("pulls/%d", number), &got); err != nil {
		return pullRequest{}, err
	}
	return c.movedTo(ctx, pullRequest{number: number, url: got.URL, head: got.Head.SHA, base: got.Base.SHA})
}

func (c Check) movedTo(ctx context.Context, pr pullRequest) (pullRequest, error) {
	var files []struct {
		Patch string `json:"patch"`
	}
	if err := c.get(ctx, fmt.Sprintf("pulls/%d/files?per_page=100", pr.number), &files); err != nil {
		return pr, err
	}
	pins := map[pin.Version]bool{}
	for _, f := range files {
		addedPins(f.Patch, pins)
	}
	if len(pins) != 1 {
		return pr, fmt.Errorf("%s moves Rumblestrip's pins to %d commits, not one: move them with the candidate's rumblestrip init", pr.url, len(pins))
	}
	pr.to = slices.Collect(maps.Keys(pins))[0]
	return pr, nil
}

// WHY: init moves every caller to one Rumblestrip, so the pins the pull
// request adds name one commit.
func addedPins(patch string, pins map[pin.Version]bool) {
	for l := range strings.Lines(patch) {
		added, ok := strings.CutPrefix(l, "+")
		if p, isPin := pin.ReadLine(added); ok && isPin && p.Tag != "" {
			pins[p] = true
		}
	}
}

// WHY: the gates run in the image ci.yml publishes for a commit of main,
// and for no other: a candidate off main, or before its image, can't run.
func (c Check) ready(ctx context.Context, commit string) error {
	on, err := c.compare(ctx, "main", commit)
	if err != nil {
		return err
	}
	if on != "identical" && on != "behind" {
		return fmt.Errorf("%.7s isn't on main (GitHub says it is %s of it), and ci.yml publishes Rumblestrip's image for main's commits alone: push it and merge it first", commit, on)
	}
	published, err := c.Published(ctx, pin.ImageTag(commit))
	switch {
	case err != nil:
		return fmt.Errorf("is Rumblestrip's image for %.7s published? %w", commit, err)
	case !published:
		return fmt.Errorf("%s isn't published yet: main's ci.yml run publishes it once it passes, so wait for it", pin.Image(commit))
	}
	return nil
}

// WHY: a candidate the sandbox's main already holds proves nothing new,
// and moving back would leave the sandbox behind.
func (c Check) newer(ctx context.Context, commit string) (string, error) {
	yml, _, err := c.file(ctx, "contents/"+caller+"?ref=main")
	if err != nil {
		return "", err
	}
	current, err := initrepo.Pinned(yml)
	if err != nil {
		return "", fmt.Errorf("the sandbox's main: %w", err)
	}
	since, err := c.compare(ctx, commit, current)
	if err == nil && (since == "ahead" || since == "identical") {
		err = fmt.Errorf("%.7s is no newer than %.7s, which the sandbox's main pins: pin a later commit of main", commit, current)
	}
	return current, err
}

func (c Check) compare(ctx context.Context, base, head string) (string, error) {
	var got struct {
		Status string `json:"status"`
	}
	err := c.get(ctx, home+"compare/"+base+"..."+head, &got)
	return got.Status, err
}

// WHY: a file the repository lacks is GitHub's 404.
func (c Check) file(ctx context.Context, path string) ([]byte, bool, error) {
	var got struct {
		Content string `json:"content"`
	}
	err := c.get(ctx, path, &got)
	if e, ok := errors.AsType[*ghapi.HTTPError](err); ok && e.Status == http.StatusNotFound {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	data, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(got.Content, "\n", ""))
	return data, true, err
}

// WHY: a path is the sandbox's unless it names another repository.
func (c Check) get(ctx context.Context, path string, out any) error {
	if !strings.HasPrefix(path, "repos/") {
		path = "repos/" + repo + "/" + path
	}
	body, err := c.API.Call(ctx, ghapi.Request{Method: http.MethodGet, Path: path})
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("GitHub's answer to %s: %w", path, err)
	}
	return nil
}
