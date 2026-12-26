// Package approved says which commits of a pull request the owner
// approved: those they approved since they last requested changes.
// Another member's approval counts for nothing. CI's review sheet reads
// it, and an approved commit's files stay approved through rebases.
package approved

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
)

// PullRequest is pull request Number of Repo, owner/name, and Owner, the
// login whose reviews alone count: the one rumblestrip init wrote in the
// app's caller.
type PullRequest struct {
	Repo   string
	Number int
	Owner  string
}

// Review is a review of a pull request, as GitHub lists them: its author,
// nil for a deleted account, its state, and the commit it reviewed.
type Review struct {
	User   *Account `json:"user"`
	State  string   `json:"state"`
	Commit string   `json:"commit_id"`
}

// Account is a GitHub account, by its login.
type Account struct {
	Login string `json:"login"`
}

// WHY: GitHub lists a hundred at a time.
const perPage = 100

// Commits reads every review of pr through api, and returns the commits
// the owner approved since they last requested changes (see Approvals).
// An error from GitHub stops here, so it never stands for "not approved".
func Commits(ctx context.Context, api ghapi.API, pr PullRequest) ([]string, error) {
	var all []Review
	for page := 1; ; page++ {
		path := fmt.Sprintf("repos/%s/pulls/%d/reviews?per_page=%d&page=%d", pr.Repo, pr.Number, perPage, page)
		out, err := api.Call(ctx, ghapi.Request{Method: "GET", Path: path})
		if err != nil {
			return nil, fmt.Errorf("approved: %w", err)
		}
		var reviews []Review
		if err := json.Unmarshal(out, &reviews); err != nil {
			return nil, fmt.Errorf("approved: read %s: %w", path, err)
		}
		all = append(all, reviews...)
		if len(reviews) < perPage {
			return Approvals(pr.Owner, all), nil
		}
	}
}

// Approvals returns the commits owner approved since they last requested
// changes, each once, oldest first, among reviews listed oldest first, as
// GitHub lists them. Logins are compared as GitHub does, whatever their
// case. As on GitHub, a comment changes nothing. GitHub rewrites a
// dismissed review's state in place, and the agent's App may dismiss the
// owner's "changes requested": any dismissed review of theirs withdraws
// every approval before it, so they approve again.
func Approvals(owner string, reviews []Review) []string {
	var commits []string
	for _, r := range reviews {
		if r.User == nil || !strings.EqualFold(r.User.Login, owner) {
			continue
		}
		switch {
		case r.State == "CHANGES_REQUESTED" || r.State == "DISMISSED":
			commits = nil
		case r.State == "APPROVED" && !slices.Contains(commits, r.Commit):
			commits = append(commits, r.Commit)
		}
	}
	return commits
}
