package comment_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/McReaper/rumblestrip-go/internal/comment"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
	"github.com/McReaper/rumblestrip-go/internal/review"
)

// WHY: the fake answers the comments' one page, records each write as its
// method, path and fields, and fails the writes it is told to with
// GitHub's status, by method and path.
type sheetGitHub struct {
	comments []map[string]any
	status   map[string]int
	writes   []string
}

func (f *sheetGitHub) Call(_ context.Context, r ghapi.Request) ([]byte, error) {
	if r.Method == "GET" {
		return json.Marshal(f.comments)
	}
	key := r.Method + " " + r.Path
	f.writes = append(f.writes, strings.TrimSpace(key+" "+string(r.Body)))
	if status, ok := f.status[key]; ok {
		return nil, fmt.Errorf("gh api: %w", &ghapi.HTTPError{Status: status, Message: fmt.Sprintf("(HTTP %d)", status)})
	}
	return []byte(`{"html_url": "https://github.com/o/r/pull/7#issuecomment-55"}`), nil
}

func sheetOf(approval review.State, update bool) comment.Sheet {
	return comment.Sheet{
		Markdown: "the sheet", Labels: map[string]bool{"human-review": approval == review.Waiting},
		Approval: approval, Head: "h1", Owner: "octo", Update: update,
	}
}

const (
	postComment = `POST repos/o/r/issues/7/comments {"body":"the sheet"}`
	takeOff     = "DELETE repos/o/r/issues/7/labels/human-review"
	label       = `{"color":"FBCA04","description":"Waiting for the owner's approval: Rumblestrip's comment says what to read","name":"human-review"}`
	putOn       = `POST repos/o/r/issues/7/labels {"labels":["human-review"]}`
)

func approvalStatus(state, description, link string) string {
	return fmt.Sprintf(`POST repos/o/r/statuses/h1 {"context":"Rumblestrip / Owner approval","description":%q,"state":%q,"target_url":%q}`, description, state, link)
}

// WHY: the comment, then the labels, then the owner's approval status the
// ruleset requires, which links to the comment: pending while something
// is theirs to approve. A bot's dependency update with nothing of theirs
// and no comment yet merges without a word: its status links to the pull
// request. One that had a comment keeps it up to date.
func TestTheSheetPostsTheCommentTheLabelsAndTheOwnersApproval(t *testing.T) {
	comment55 := "https://github.com/o/r/pull/7#issuecomment-55"
	had := []map[string]any{{"id": 55, "body": "<!-- rumblestrip -->\nan older sheet"}}
	for _, c := range []struct {
		name     string
		sheet    comment.Sheet
		comments []map[string]any
		want     []string
	}{
		{"waiting", sheetOf(review.Waiting, false), nil, []string{postComment, "POST repos/o/r/labels " + label, putOn, approvalStatus("pending", "Waiting for octo's approval: Rumblestrip's comment says what to read", comment55)}},
		{"approved", sheetOf(review.Approved, false), nil, []string{postComment, takeOff, approvalStatus("success", "Approved by octo", comment55)}},
		{"nothing to approve", sheetOf(review.NothingToApprove, false), nil, []string{postComment, takeOff, approvalStatus("success", "Nothing to approve", comment55)}},
		{"a bot's update, nothing to approve", sheetOf(review.NothingToApprove, true), nil, []string{approvalStatus("success", "Nothing to approve", "https://github.com/o/r/pull/7")}},
		{"a bot's update that had a comment", sheetOf(review.NothingToApprove, true), had, []string{`PATCH repos/o/r/issues/comments/55 {"body":"the sheet"}`, takeOff, approvalStatus("success", "Nothing to approve", comment55)}},
		{"a bot's update waiting", sheetOf(review.Waiting, true), nil, []string{postComment, "POST repos/o/r/labels " + label, putOn, approvalStatus("pending", "Waiting for octo's approval: Rumblestrip's comment says what to read", comment55)}},
	} {
		gh := &sheetGitHub{comments: c.comments, status: map[string]int{takeOff: 404}}
		if err := on(gh).PostSheet(t.Context(), c.sheet); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if diff := cmp.Diff(c.want, gh.writes); diff != "" {
			t.Errorf("%s: the writes (-want +got):\n%s", c.name, diff)
		}
	}
}

// WHY: the repository has the label already: it is updated, as gh label
// create --force does, and the pull request takes it.
func TestALabelTheRepositoryHasIsUpdatedThenPutOn(t *testing.T) {
	gh := &sheetGitHub{status: map[string]int{"POST repos/o/r/labels": 422}}
	if err := on(gh).PostSheet(t.Context(), sheetOf(review.Waiting, false)); err != nil {
		t.Fatal(err)
	}
	if want := "PATCH repos/o/r/labels/human-review " + label; len(gh.writes) < 4 || gh.writes[2] != want || gh.writes[3] != putOn {
		t.Errorf("the writes: %q, want %q then %q", gh.writes, want, putOn)
	}
}

// WHY: GitHub's 404 on taking a label off says the pull request doesn't
// carry it. Any other failure, there or on the status, stops the step:
// it never stands for a label taken off, nor for a status posted.
func TestAFailedLabelOrStatusStopsThePost(t *testing.T) {
	for name, c := range map[string]struct {
		approval review.State
		key      string
		status   int
	}{
		"taking the label off":    {review.Approved, takeOff, 403},
		"creating the label":      {review.Waiting, "POST repos/o/r/labels", 403},
		"putting the label on":    {review.Waiting, "POST repos/o/r/issues/7/labels", 410},
		"the approval status":     {review.Approved, "POST repos/o/r/statuses/h1", 422},
		"posting the comment":     {review.Approved, "POST repos/o/r/issues/7/comments", 403},
		"the status, a bot quiet": {review.NothingToApprove, "POST repos/o/r/statuses/h1", 500},
	} {
		gh := &sheetGitHub{status: map[string]int{takeOff: 404, c.key: c.status}}
		if err := on(gh).PostSheet(t.Context(), sheetOf(c.approval, c.approval == review.NothingToApprove)); err == nil {
			t.Errorf("%s: GitHub's %d passed: %q", name, c.status, gh.writes)
		}
	}
}

// WHY: the fake fails each call in fail once with GitHub's 503, then
// answers as next does.
type flaky struct {
	next ghapi.API
	fail map[string]bool
}

func (f flaky) Call(ctx context.Context, r ghapi.Request) ([]byte, error) {
	if key := r.Method + " " + r.Path; f.fail[key] {
		f.fail[key] = false
		return nil, fmt.Errorf("gh api: %w", &ghapi.HTTPError{Status: 503, Message: "(HTTP 503)"})
	}
	return f.next.Call(ctx, r)
}

// WHY: GitHub answers 5xx now and then. Taking the label off, updating
// it, putting it on and posting the status each do twice what they do
// once: GitHub's 5xx on them is tried again rather than failing the job.
func TestAWriteThatMaySendTwiceIsTriedAgainOnA5xx(t *testing.T) {
	for approval, keys := range map[review.State][]string{
		review.Approved: {takeOff, "POST repos/o/r/statuses/h1"},
		review.Waiting:  {"PATCH repos/o/r/labels/human-review", "POST repos/o/r/issues/7/labels"},
	} {
		gh := &sheetGitHub{status: map[string]int{takeOff: 404, "POST repos/o/r/labels": 422}}
		fail := map[string]bool{}
		for _, k := range keys {
			fail[k] = true
		}
		retrying := ghapi.Retrying{API: flaky{next: gh, fail: fail}, Pause: func(context.Context, time.Duration) error { return nil }}
		err := on(retrying).PostSheet(t.Context(), sheetOf(approval, false))
		if last := gh.writes[len(gh.writes)-1]; err != nil || !strings.HasPrefix(last, "POST repos/o/r/statuses/h1 ") {
			t.Errorf("%s, a 503 on %v: %v; the last write %q, want the status", approval, keys, err, last)
		}
	}
}
