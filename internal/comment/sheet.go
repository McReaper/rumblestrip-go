package comment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
	"github.com/McReaper/rumblestrip-go/internal/review"
)

// Sheet is the review sheet as CI posts it: the comment's Markdown,
// Rumblestrip's labels, each to put on (true) or take off (false), where
// the owner's approval stands, the commit whose approval status that is,
// the owner's login, and whether the pull request is a bot's dependency
// update alone.
type Sheet struct {
	Markdown string
	Labels   map[string]bool
	Approval review.State
	Head     string
	Owner    string
	Update   bool
}

// WHY: the ruleset requires the status by this name.
const approvalContext = "Rumblestrip / Owner approval"

// PostSheet posts s: the comment and the labels, then the owner's approval
// status on s.Head, which links to the comment. A bot's dependency update
// gets the comment and labels only when something of the owner's waits,
// or waited: one with nothing to approve and no comment yet merges
// without a word, and its status links to the pull request. An error from
// GitHub stops here, so it never stands for a label or a status.
func (c Comment) PostSheet(ctx context.Context, s Sheet) error {
	link := fmt.Sprintf("https://github.com/%s/pull/%d", c.Repo, c.Number)
	quiet, err := c.quiet(ctx, s)
	if err != nil {
		return err
	}
	if !quiet {
		if link, err = c.Post(ctx, s.Markdown); err != nil {
			return err
		}
		if err := c.label(ctx, s.Labels); err != nil {
			return err
		}
	}
	return c.status(ctx, s, link)
}

func (c Comment) quiet(ctx context.Context, s Sheet) (bool, error) {
	if !s.Update || s.Approval != review.NothingToApprove {
		return false, nil
	}
	_, found, err := c.find(ctx)
	return !found, err
}

func (c Comment) label(ctx context.Context, labels map[string]bool) error {
	for _, name := range slices.Sorted(maps.Keys(labels)) {
		var err error
		if labels[name] {
			err = c.putOn(ctx, name)
		} else {
			err = c.takeOff(ctx, name)
		}
		if err != nil {
			return fmt.Errorf("comment: the label %s: %w", name, err)
		}
	}
	return nil
}

// WHY: the label is created, or updated when the repository has it, as gh
// label create --force does, before the pull request takes it. Each write
// but the creation does twice what it does once, so GitHub's 5xx is tried
// again.
func (c Comment) putOn(ctx context.Context, name string) error {
	label := map[string]string{"name": name, "color": "FBCA04", "description": "Waiting for the owner's approval: Rumblestrip's comment says what to read"}
	err := c.send(ctx, ghapi.Request{Method: http.MethodPost, Path: fmt.Sprintf("repos/%s/labels", c.Repo)}, label)
	if status(err) == http.StatusUnprocessableEntity {
		err = c.send(ctx, ghapi.Request{Method: http.MethodPatch, Path: fmt.Sprintf("repos/%s/labels/%s", c.Repo, url.PathEscape(name)), Repeat: ghapi.Again}, label)
	}
	if err != nil {
		return err
	}
	return c.send(ctx, ghapi.Request{Method: http.MethodPost, Path: fmt.Sprintf("repos/%s/issues/%d/labels", c.Repo, c.Number), Repeat: ghapi.Again}, map[string][]string{"labels": {name}})
}

// WHY: a write sends its fields as JSON.
func (c Comment) send(ctx context.Context, r ghapi.Request, fields any) error {
	body, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	r.Body = body
	_, err = c.API.Call(ctx, r)
	return err
}

// WHY: a label the pull request doesn't carry is off already: GitHub's
// 404 says so. A 5xx is tried again, as taking it off twice does no harm;
// any other answer is a failure.
func (c Comment) takeOff(ctx context.Context, name string) error {
	_, err := c.API.Call(ctx, ghapi.Request{Method: http.MethodDelete, Path: fmt.Sprintf("repos/%s/issues/%d/labels/%s", c.Repo, c.Number, url.PathEscape(name)), Repeat: ghapi.Again})
	if status(err) == http.StatusNotFound {
		return nil
	}
	return err
}

func status(err error) int {
	if e, ok := errors.AsType[*ghapi.HTTPError](err); ok {
		return e.Status
	}
	return 0
}

// WHY: the ruleset waits on the status while it is pending, and the owner
// reads its description in the checks list. Posted twice, it reads the
// same, so GitHub's 5xx is tried again.
func (c Comment) status(ctx context.Context, s Sheet, link string) error {
	state, description := "success", "Nothing to approve"
	switch s.Approval {
	case review.Waiting:
		state, description = "pending", "Waiting for "+s.Owner+"'s approval: Rumblestrip's comment says what to read"
	case review.Approved:
		description = "Approved by " + s.Owner
	case review.NothingToApprove:
	}
	fields := map[string]string{"state": state, "context": approvalContext, "description": description, "target_url": link}
	if err := c.send(ctx, ghapi.Request{Method: http.MethodPost, Path: fmt.Sprintf("repos/%s/statuses/%s", c.Repo, s.Head), Repeat: ghapi.Again}, fields); err != nil {
		return fmt.Errorf("comment: the owner's approval status: %w", err)
	}
	return nil
}
