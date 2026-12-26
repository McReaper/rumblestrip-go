// Package approved says which commit of a pull request the owner approved:
// the one their latest review approves, if it does. Another member's
// approval counts for nothing, and the owner's later "changes requested"
// withdraws theirs. CI's review sheet reads it.
package approved

import (
	"context"
	"encoding/json"
	"fmt"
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

// Commit reads every review of pr through api, and returns the commit the
// owner's latest review approves; "" when it approves none. An error from
// GitHub stops here, so it never stands for "not approved".
func Commit(ctx context.Context, api ghapi.API, pr PullRequest) (string, error) {
	var all []Review
	for page := 1; ; page++ {
		path := fmt.Sprintf("repos/%s/pulls/%d/reviews?per_page=%d&page=%d", pr.Repo, pr.Number, perPage, page)
		out, err := api.Call(ctx, ghapi.Request{Method: "GET", Path: path})
		if err != nil {
			return "", fmt.Errorf("approved: %w", err)
		}
		var reviews []Review
		if err := json.Unmarshal(out, &reviews); err != nil {
			return "", fmt.Errorf("approved: read %s: %w", path, err)
		}
		all = append(all, reviews...)
		if len(reviews) < perPage {
			return Latest(pr.Owner, all), nil
		}
	}
}

// Latest returns the commit owner's latest review approves, among reviews
// listed oldest first, as GitHub lists them; "" when it approves none.
// Logins are compared as GitHub does, whatever their case. As on GitHub, a
// comment leaves the approval before it standing, and "changes requested"
// or a dismissal withdraws it.
func Latest(owner string, reviews []Review) string {
	commit := ""
	for _, r := range reviews {
		if r.User == nil || !strings.EqualFold(r.User.Login, owner) {
			continue
		}
		switch r.State {
		case "APPROVED":
			commit = r.Commit
		case "CHANGES_REQUESTED", "DISMISSED":
			commit = ""
		}
	}
	return commit
}
