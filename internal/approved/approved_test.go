package approved_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/approved"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
)

func by(login, state, commit string) approved.Review {
	return approved.Review{User: &approved.Account{Login: login}, State: state, Commit: commit}
}

// WHY: the owner's approval status is theirs alone to give: another
// member's approval counts for nothing, and the owner's "changes
// requested" withdraws every approval before it, dismissed or not. Each
// approval since counts, so what an earlier commit approved holds through
// later ones.
func TestOnlyTheOwnersApprovalsSinceTheyLastRequestedChangesCount(t *testing.T) {
	for _, c := range []struct {
		name    string
		reviews []approved.Review
		want    []string
	}{
		{"the owner's approval", []approved.Review{by("octo", "APPROVED", "c1")}, []string{"c1"}},
		{"another member's approval", []approved.Review{by("teammate", "APPROVED", "c1")}, nil},
		{"the owner's login in another case", []approved.Review{by("Octo", "APPROVED", "c1")}, []string{"c1"}},
		{"the owner's approval, then their changes requested", []approved.Review{by("octo", "APPROVED", "c1"), by("octo", "CHANGES_REQUESTED", "c1")}, nil},
		{"changes requested between two approvals", []approved.Review{by("octo", "APPROVED", "c1"), by("octo", "CHANGES_REQUESTED", "c1"), by("octo", "APPROVED", "c2")}, []string{"c2"}},
		{"two approvals, the first one twice", []approved.Review{by("octo", "APPROVED", "c1"), by("octo", "APPROVED", "c1"), by("octo", "APPROVED", "c2")}, []string{"c1", "c2"}},
		{"the owner's approval, then their comment", []approved.Review{by("octo", "APPROVED", "c1"), by("octo", "COMMENTED", "c2")}, []string{"c1"}},
		{"an approval, then a dismissed one", []approved.Review{by("octo", "APPROVED", "c1"), by("octo", "DISMISSED", "c2")}, nil},
		{"an approval, then changes requested, dismissed", []approved.Review{by("octo", "APPROVED", "c1"), by("octo", "DISMISSED", "c1")}, nil},
		{"a dismissed review, then an approval", []approved.Review{by("octo", "DISMISSED", "c1"), by("octo", "APPROVED", "c2")}, []string{"c2"}},
		{"another member's changes requested", []approved.Review{by("octo", "APPROVED", "c1"), by("teammate", "CHANGES_REQUESTED", "c2")}, []string{"c1"}},
		{"a deleted account's approval", []approved.Review{{State: "APPROVED", Commit: "c1"}}, nil},
		{"no review", nil, nil},
	} {
		if got := approved.Approvals("octo", c.reviews); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// WHY: the fake answers like GitHub's reviews API, a hundred at a time from
// the list it holds, or fails every call.
type fakeGitHub struct {
	reviews []approved.Review
	fail    bool
	calls   []string
}

func (f *fakeGitHub) Call(_ context.Context, r ghapi.Request) ([]byte, error) {
	f.calls = append(f.calls, r.Method+" "+r.Path)
	if f.fail {
		return nil, &ghapi.HTTPError{Status: 404, Message: "Not Found (HTTP 404)"}
	}
	var page int
	if _, err := fmt.Sscanf(r.Path[strings.LastIndex(r.Path, "page=")+len("page="):], "%d", &page); err != nil {
		return nil, err
	}
	from, to := min((page-1)*100, len(f.reviews)), min(page*100, len(f.reviews))
	return json.Marshal(f.reviews[from:to])
}

// WHY: the owner's latest review may be past the first hundred, so every
// page is read; and an error from GitHub is no answer, not "not approved".
func TestCommitsReadsEveryPageAndStopsWhenGitHubFails(t *testing.T) {
	pr := approved.PullRequest{Repo: "o/r", Number: 7, Owner: "octo"}
	reviews := make([]approved.Review, 100, 101)
	for i := range reviews {
		reviews[i] = by("octo", "APPROVED", "c1")
	}
	gh := &fakeGitHub{reviews: append(reviews, by("octo", "CHANGES_REQUESTED", "c1"))}
	if got, err := approved.Commits(t.Context(), gh, pr); got != nil || err != nil || len(gh.calls) != 2 || gh.calls[0] != "GET repos/o/r/pulls/7/reviews?per_page=100&page=1" {
		t.Errorf("changes requested on the second page: %q, %v, calls %v", got, err, gh.calls)
	}
	gh = &fakeGitHub{reviews: reviews}
	if got, err := approved.Commits(t.Context(), gh, pr); !slices.Equal(got, []string{"c1"}) || err != nil || len(gh.calls) != 2 {
		t.Errorf("a full first page, then an empty one: %q, %v, calls %v", got, err, gh.calls)
	}
	if got, err := approved.Commits(t.Context(), &fakeGitHub{fail: true}, pr); got != nil || err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Errorf("GitHub failing: %q, %v", got, err)
	}
}
