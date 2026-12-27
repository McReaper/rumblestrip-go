package ci_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/McReaper/rumblestrip-go/internal/ci"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
)

const (
	pullKey   = "GET repos/o/r/pulls/7 2026-03-10"
	mergeKey  = "PUT repos/o/r/pulls/7/merge-async 2026-03-10"
	followKey = "GET repos/o/r/pulls/7/merge-async/u1 2026-03-10"
)

// WHY: pull request #7 as GitHub gives it, its state, whether it merged and
// its head given as "open false h1", its description ending with
// Rumblestrip's line; the 2026-03-10 API version gives no merge commit,
// the default one does. Its asynchronous merge, u1, ends with result, its
// status then GitHub's message; #9 is the next in its stack.
func mergeGitHub(t *testing.T, state, result string) *fakeGitHub {
	t.Helper()
	f := strings.Fields(state)
	pull := map[string]any{
		"number": 7, "state": f[0], "merged": f[1] == "true", "head": map[string]string{"ref": "feat/x", "sha": f[2]}, "base": map[string]string{"ref": "main"},
		"title": "feat(notes): a short title is refused", "body": "Why it changes.\r\n\r\n\U0001F9F0 Built with [Rumblestrip](https://github.com/McReaper/rumblestrip-go)\n",
	}
	status, message, _ := strings.Cut(result, " ")
	return newGitHub(t, map[string]string{
		pullKey:                     jsonOf(t, pull),
		"GET repos/o/r/pulls/7":     `{"number": 7, "merge_commit_sha": "m1"}`,
		"GET users/octo 2026-03-10": `{"login": "octo", "id": 1, "type": "User"}`,
		"GET repos/o/r/pulls?state=open&base=feat%2Fx 2026-03-10": `[{"number": 9, "state": "open", "base": {"ref": "feat/x"}}]`,
		mergeKey:                            `{"status": "queued", "details": {"uuid": "u1"}}`,
		"GET repos/o/r/rules/branches/main": `[{"type": "pull_request", "ruleset_id": 1}]`,
		followKey:                           jsonOf(t, map[string]any{"status": status, "details": map[string]string{"message": message}}),
	})
}

func merging(gh ghapi.API) ci.Merge {
	return ci.Merge{API: gh, Repo: "o/r", Number: 7, Head: "h1", Default: "main", Owner: "octo", Release: "v0.2.8", Pause: func(context.Context, time.Duration) error { return nil }}
}

// WHY: the commit is the pull request's title and description, with the
// owner as co-author and the Rumblestrip that merged it, never the agent's
// commits' messages; the merge is of the commit the run judged. The
// comment says where it went, and what is next in the stack.
func TestTheMergeLandsThePullRequestAsItsTitleAndDescription(t *testing.T) {
	gh := mergeGitHub(t, "open false h1", "merged")
	got, err := merging(gh).Land(t.Context())
	if want := (ci.Merged{Log: "merged", Status: "✅ Merged into `main` as m1. Next in the stack: #9."}); err != nil || got != want {
		t.Errorf("Land = %+v, %v; want %+v", got, err, want)
	}
	var sent map[string]string
	for _, c := range gh.calls {
		if c.Method == "PUT" {
			if err := json.Unmarshal(c.Body, &sent); err != nil {
				t.Fatal(err)
			}
		}
	}
	want := map[string]string{
		"merge_method": "squash", "sha": "h1", "commit_title": "feat(notes): a short title is refused (#7)",
		"commit_message": "Why it changes.\n\nCo-authored-by: octo <1+octo@users.noreply.github.com>\nBuilt-with: Rumblestrip v0.2.8 <https://github.com/McReaper/rumblestrip-go>",
	}
	if diff := cmp.Diff(want, sent); diff != "" {
		t.Errorf("the merge sent (-want +got):\n%s", diff)
	}
}

// WHY: a pull request merged already, or pushed to since the run's commit,
// is another run's to merge: this one merges nothing, and says so.
func TestAMergedOrMovedPullRequestIsAnotherRunsToMerge(t *testing.T) {
	for state, want := range map[string]string{
		"closed true h1":  "already merged",
		"open false h2":   "pull request #7 moved on (open false h2): its own run merges it",
		"closed false h1": "pull request #7 moved on (closed false h1): its own run merges it",
	} {
		gh := mergeGitHub(t, state, "")
		got, err := merging(gh).Land(t.Context())
		if err != nil || got != (ci.Merged{Log: want}) || len(gh.calls) != 1 {
			t.Errorf("%s: %+v, %v after %d calls; want %q and no merge", state, got, err, len(gh.calls), want)
		}
	}
}

// WHY: only GitHub's answer says the merge happened. A merge it refuses,
// whether it starts or not, gives no uuid of, or leaves pending, fails
// Merge, saying why in the log and the comment; none passes for "already
// merged or queued". The merge queue takes it as GitHub says it does, and
// one may hold a merge GitHub gave no uuid of.
func TestOnlyGitHubsAnswerSaysTheMergeHappened(t *testing.T) {
	for _, c := range []struct {
		name   string
		result string
		change func(*fakeGitHub)
		status string
	}{
		{"queued", "enqueued", func(*fakeGitHub) {}, "⏳ In the merge queue."},
		{"refused", "failed Repository rule violations found", func(*fakeGitHub) {}, "❌ GitHub refused the merge: Repository rule violations found"},
		{"refused at once", "", func(gh *fakeGitHub) { delete(gh.answers, mergeKey) }, "❌ GitHub refused the merge: Pull Request is not mergeable"},
		{"no uuid", "", func(gh *fakeGitHub) { gh.answers[mergeKey] = `{"status": "queued", "details": {}}` }, "❌ GitHub gave no merge to follow: re-run the Merge job."},
		{"no uuid, with a merge queue", "", func(gh *fakeGitHub) {
			gh.answers[mergeKey] = `{"status": "queued", "details": {}}`
			gh.answers["GET repos/o/r/rules/branches/main"] = `[{"type": "pull_request"}, {"type": "merge_queue"}]`
		}, "❌ GitHub gave no merge to follow: the repository's merge queue holds it."},
		{"no uuid, the rules unread", "", func(gh *fakeGitHub) {
			gh.answers[mergeKey] = `{"status": "queued", "details": {}}`
			gh.status["GET repos/o/r/rules/branches/main"] = 403
		}, "❌ GitHub gave no merge to follow: re-run the Merge job."},
		{"an empty answer", "", func(gh *fakeGitHub) { gh.answers[mergeKey] = "" }, "❌ GitHub gave no merge to follow: re-run the Merge job."},
		{"pending", "queued", func(*fakeGitHub) {}, "❌ The merge is still pending after five minutes: re-run the Merge job."},
	} {
		gh := mergeGitHub(t, "open false h1", c.result)
		c.change(gh)
		got, err := merging(notMergeable{gh}).Land(t.Context())
		if refused, ok := errors.AsType[ci.Refusal](err); ok {
			got.Status = refused.Status
		}
		if got.Status != c.status || (err == nil) != strings.HasPrefix(c.status, "⏳") {
			t.Errorf("%s: %+v, %v; want status %q", c.name, got, err, c.status)
		}
	}
}

// WHY: GitHub's reason may span lines, and a line of it that reads as a
// workflow command would be one: the annotation is a line, its title and
// reason escaped.
func TestARefusalsAnnotationIsOneLine(t *testing.T) {
	r := ci.Refusal{Title: "GitHub refused the merge, twice", Detail: "100% sure\n::error::forged"}
	if got, want := r.Annotation(), "::error title=GitHub refused the merge%2C twice::100%25 sure%0A::error::forged\n"; got != want {
		t.Errorf("Annotation = %q, want %q", got, want)
	}
}

// WHY: GitHub refuses a merge with a 405 and its reason, which gh prints
// after its own line.
type notMergeable struct{ *fakeGitHub }

func (n notMergeable) Call(ctx context.Context, r ghapi.Request) ([]byte, error) {
	if _, ok := n.answers[mergeKey]; !ok && r.Method == "PUT" {
		return nil, fmt.Errorf("gh api: %w", &ghapi.HTTPError{Status: 405, Message: "gh: Pull Request is not mergeable (HTTP 405)\n{\"message\":\"Pull Request is not mergeable\",\"status\":\"405\"}"})
	}
	return n.fakeGitHub.Call(ctx, r)
}

// WHY: the merge commit names the Rumblestrip that merged it: with none,
// Merge stops and says why, rather than write a trailer that names none.
// A failed read of the pull request stops it too, and merges nothing.
func TestTheMergeStopsWithoutARelease(t *testing.T) {
	gh := mergeGitHub(t, "open false h1", "merged")
	m := merging(gh)
	m.Release = ""
	var refused ci.Refusal
	if _, err := m.Land(t.Context()); !errors.As(err, &refused) || refused.Status != "❌ Rumblestrip named no release for the merge commit: its image records no commit." || len(gh.calls) != 1 {
		t.Errorf("no release: %v after %d calls", err, len(gh.calls))
	}
	failing := mergeGitHub(t, "open false h1", "merged")
	failing.status[pullKey] = 502
	if _, err := merging(failing).Land(t.Context()); err == nil || errors.As(err, &refused) || len(failing.calls) != 1 {
		t.Errorf("GitHub's 502: %v after %d calls, want GitHub's error and no merge", err, len(failing.calls))
	}
}

// WHY: GitHub may have merged the pull request though it answered the
// merge with a 5xx: the merge is sent once, and the pull request, read
// again, says whether it merged. A 5xx on one that didn't merge says
// nothing of it: Merge fails, to run again, and blames no refusal.
func TestAMergeGitHubAnswered5xxIsReadAgain(t *testing.T) {
	for merged, want := range map[bool]string{true: "✅ Merged into `main` as m1. Next in the stack: #9.", false: ""} {
		gh := mergeGitHub(t, "open false h1", "merged")
		after := mergeGitHub(t, "closed true h1", "").answers[pullKey]
		down := failingMerge{gh, 502, merged, after}
		got, err := merging(ghapi.Retrying{API: down, Pause: func(context.Context, time.Duration) error { return nil }}).Land(t.Context())
		puts := 0
		for _, c := range gh.calls {
			if c.Method == "PUT" {
				puts++
			}
		}
		_, refusal := errors.AsType[ci.Refusal](err)
		if puts != 1 || got.Status != want || refusal || (err == nil) != merged || (err != nil && !strings.Contains(err.Error(), "re-run the Merge job")) {
			t.Errorf("merged %v: %+v, %v after %d merges; want status %q, and a plain error to re-run Merge when it didn't merge", merged, got, err, puts, want)
		}
	}
}

// WHY: GitHub answers the merge with status, having merged it when merged
// is true: the pull request reads then as after.
type failingMerge struct {
	*fakeGitHub
	status int
	merged bool
	after  string
}

func (f failingMerge) Call(ctx context.Context, r ghapi.Request) ([]byte, error) {
	if r.Method != "PUT" {
		return f.fakeGitHub.Call(ctx, r)
	}
	f.calls = append(f.calls, r)
	if f.merged {
		f.answers[pullKey] = f.after
	}
	return nil, fmt.Errorf("gh api: %w", &ghapi.HTTPError{Status: f.status, Message: fmt.Sprintf("gh: Server Error (HTTP %d)", f.status)})
}
