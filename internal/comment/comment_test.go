package comment_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/McReaper/rumblestrip-go/internal/comment"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
)

// WHY: the fake answers like GitHub's comments API from its pages, records
// the writes, and fails the first calls it is told to with an HTTP status.
type fakeGitHub struct {
	pages  [][]map[string]any
	writes []ghapi.Request
	fail   []int
	calls  int
}

func (f *fakeGitHub) Call(_ context.Context, r ghapi.Request) ([]byte, error) {
	f.calls++
	if len(f.fail) > 0 {
		status := f.fail[0]
		f.fail = f.fail[1:]
		return nil, fmt.Errorf("gh api: %w", &ghapi.HTTPError{Status: status, Message: fmt.Sprintf(`{"message": "down"} (HTTP %d)`, status)})
	}
	if r.Method == "GET" {
		var page int
		if _, err := fmt.Sscanf(r.Path[strings.LastIndex(r.Path, "page=")+len("page="):], "%d", &page); err != nil {
			return nil, err
		}
		if page > len(f.pages) {
			return []byte("[]"), nil
		}
		return json.Marshal(f.pages[page-1])
	}
	f.writes = append(f.writes, r)
	return []byte(`{"html_url": "https://github.com/o/r/pull/7#issuecomment-55"}`), nil
}

func comments(n int, from int) []map[string]any {
	out := make([]map[string]any, 0, n)
	for i := range n {
		out = append(out, map[string]any{"id": from + i, "body": "a person's comment"})
	}
	return out
}

const sheet = "<!-- rumblestrip -->\n<!-- rumblestrip status -->\n⏳ The checks are running.\n<!-- /rumblestrip status -->\n\n## For you\n"

func on(api ghapi.API) comment.Comment {
	return comment.Comment{API: api, Repo: "o/r", Number: 7}
}

func written(t *testing.T, r ghapi.Request) string {
	t.Helper()
	var body map[string]string
	if err := json.Unmarshal(r.Body, &body); err != nil {
		t.Fatal(err)
	}
	return r.Method + " " + r.Path + "\n" + body["body"]
}

func TestPostUpdatesRumblestripsCommentWhereverItIs(t *testing.T) {
	gh := &fakeGitHub{pages: [][]map[string]any{comments(100, 1), append(comments(3, 101), map[string]any{"id": 555, "body": sheet})}}
	url, err := on(gh).Post(t.Context(), "the new sheet")
	if err != nil {
		t.Fatal(err)
	}
	if url != "https://github.com/o/r/pull/7#issuecomment-55" || len(gh.writes) != 1 {
		t.Fatalf("Post = %q, writes %v", url, gh.writes)
	}
	if diff := cmp.Diff("PATCH repos/o/r/issues/comments/555\nthe new sheet", written(t, gh.writes[0])); diff != "" {
		t.Errorf("the write (-want +got):\n%s", diff)
	}
}

func TestPostWritesANewCommentWhenThePullRequestHasNone(t *testing.T) {
	gh := &fakeGitHub{pages: [][]map[string]any{comments(2, 1)}}
	if _, err := on(gh).Post(t.Context(), "the sheet"); err != nil {
		t.Fatal(err)
	}
	if len(gh.writes) != 1 || written(t, gh.writes[0]) != "POST repos/o/r/issues/7/comments\nthe sheet" {
		t.Errorf("writes %v, want one new comment", gh.writes)
	}
}

func TestRestatusRewritesOnlyTheStatusLines(t *testing.T) {
	gh := &fakeGitHub{pages: [][]map[string]any{{{"id": 55, "body": sheet}}}}
	if err := on(gh).Restatus(t.Context(), "✅ Every check passes."); err != nil {
		t.Fatal(err)
	}
	want := "PATCH repos/o/r/issues/comments/55\n<!-- rumblestrip -->\n<!-- rumblestrip status -->\n✅ Every check passes.\n<!-- /rumblestrip status -->\n\n## For you\n"
	if len(gh.writes) != 1 || written(t, gh.writes[0]) != want {
		t.Errorf("writes %v, want %q", gh.writes, want)
	}
}

func TestRestatusWritesNothingWithoutRumblestripsComment(t *testing.T) {
	gh := &fakeGitHub{pages: [][]map[string]any{comments(1, 1)}}
	if err := on(gh).Restatus(t.Context(), "✅"); err != nil || len(gh.writes) != 0 {
		t.Errorf("Restatus = %v, writes %v; want nothing written", err, gh.writes)
	}
}

// WHY: a failed call once left GitHub's error message standing for the
// comment's id (#116): an error now stops before any write.
func TestAnErrorFromGitHubStopsBeforeAnyWrite(t *testing.T) {
	gh := &fakeGitHub{fail: []int{404}, pages: [][]map[string]any{{{"id": 55, "body": sheet}}}}
	err := on(gh).Restatus(t.Context(), "✅")
	if e, ok := errors.AsType[*ghapi.HTTPError](err); !ok || e.Status != 404 || len(gh.writes) != 0 {
		t.Errorf("Restatus = %v, writes %v; want GitHub's 404 and nothing written", err, gh.writes)
	}
}

func TestA5xxFromGitHubIsTriedAgain(t *testing.T) {
	gh := &fakeGitHub{fail: []int{503, 502}, pages: [][]map[string]any{{{"id": 55, "body": sheet}}}}
	var pauses []time.Duration
	api := ghapi.Retrying{API: gh, Pause: func(_ context.Context, d time.Duration) error { pauses = append(pauses, d); return nil }}
	if _, err := on(api).Post(t.Context(), "the sheet"); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]time.Duration{2 * time.Second, 4 * time.Second}, pauses); diff != "" || len(gh.writes) != 1 {
		t.Errorf("pauses (-want +got):\n%s\nwrites %v", diff, gh.writes)
	}
}

func TestA5xxThatLastsFailsAfterThreeTries(t *testing.T) {
	gh := &fakeGitHub{fail: []int{503, 503, 503, 503}}
	api := ghapi.Retrying{API: gh, Pause: func(context.Context, time.Duration) error { return nil }}
	err := on(api).Restatus(t.Context(), "✅")
	if e, ok := errors.AsType[*ghapi.HTTPError](err); !ok || e.Status != 503 || gh.calls != 3 {
		t.Errorf("Restatus = %v after %d calls, want GitHub's 503 after 3", err, gh.calls)
	}
}
