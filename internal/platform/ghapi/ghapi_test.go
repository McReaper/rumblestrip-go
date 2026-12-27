package ghapi_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// WHY: the fake gh prints what gh api --include prints for out, and exits
// with code; it records the argv it was given.
type fakeGH struct {
	out  string
	code int
	argv []string
}

func (f *fakeGH) api() ghapi.GH {
	return ghapi.GH{Run: func(_ context.Context, _ string, argv ...string) (run.Output, error) {
		f.argv = argv
		return run.Output{Code: f.code, Stdout: []byte(f.out), Stderr: []byte("gh: the server is having a bad day\n")}, nil
	}}
}

// WHY: Retrying needs GitHub's status as a number. It comes from the
// answer's status line, not from gh's message, whose words may change.
func TestCallReadsGitHubsStatusFromTheAnswer(t *testing.T) {
	gh := &fakeGH{code: 1, out: "HTTP/2.0 503 Service Unavailable\nContent-Type: application/json\r\n\r\n{\"message\":\"down\"}"}
	_, err := gh.api().Call(t.Context(), ghapi.Request{Method: "GET", Path: "repos/o/r/issues/7/comments"})
	if e, ok := errors.AsType[*ghapi.HTTPError](err); !ok || e.Status != 503 {
		t.Errorf("Call = %v, want an HTTPError with status 503", err)
	}
}

func TestCallReturnsTheBodyWithoutTheHeaders(t *testing.T) {
	for out, want := range map[string]string{
		"HTTP/1.1 200 OK\nContent-Type: application/json\r\nX-Github-Request-Id: A:B\r\n\r\n{\"id\": 1}\n": "{\"id\": 1}\n",
		"HTTP/1.1 204 No Content\n\r\n": "",
		"[]":                            "[]",
	} {
		gh := &fakeGH{out: out}
		got, err := gh.api().Call(t.Context(), ghapi.Request{Method: "PUT", Path: "repos/o/r/rulesets/1"})
		if err != nil || string(got) != want || !slices.Contains(gh.argv, "--include") {
			t.Errorf("Call on %q = %q, %v, argv %v; want %q", out, got, err, gh.argv, want)
		}
	}
}

// WHY: the fake answers every call with status.
type failing struct {
	status int
	calls  int
}

func (f *failing) Call(context.Context, ghapi.Request) ([]byte, error) {
	f.calls++
	return nil, &ghapi.HTTPError{Status: f.status, Message: "down"}
}

func noPause(context.Context, time.Duration) error { return nil }

// WHY: GitHub may have done what it answered with a 5xx: a POST tried again
// would write a second comment.
func TestRetryingTriesAgainAGetOrAPutOnly(t *testing.T) {
	for method, want := range map[string]int{"GET": 3, "PUT": 3, "POST": 1, "PATCH": 1, "DELETE": 1} {
		f := &failing{status: 502}
		_, err := ghapi.Retrying{API: f, Pause: noPause}.Call(t.Context(), ghapi.Request{Method: method, Path: "x"})
		if e, ok := errors.AsType[*ghapi.HTTPError](err); !ok || e.Status != 502 || f.calls != want {
			t.Errorf("%s: %v after %d calls, want GitHub's 502 after %d", method, err, f.calls, want)
		}
	}
}

// WHY: a write that does twice what it does once, taking a label off say,
// is tried again whatever its method.
func TestRetryingTriesAgainAWriteThatMayBeSentTwice(t *testing.T) {
	for _, method := range []string{"POST", "PATCH", "DELETE"} {
		f := &failing{status: 503}
		_, err := ghapi.Retrying{API: f, Pause: noPause}.Call(t.Context(), ghapi.Request{Method: method, Path: "x", Repeat: ghapi.Again})
		if e, ok := errors.AsType[*ghapi.HTTPError](err); !ok || e.Status != 503 || f.calls != 3 {
			t.Errorf("%s: %v after %d calls, want GitHub's 503 after 3", method, err, f.calls)
		}
	}
}

// WHY: a write GitHub may have done when it answered a 5xx, a merge say, is
// sent once: what follows reads whether it was done.
func TestRetryingSendsOnceWhatMustGoOnce(t *testing.T) {
	f := &failing{status: 502}
	_, err := ghapi.Retrying{API: f, Pause: noPause}.Call(t.Context(), ghapi.Request{Method: "PUT", Path: "x", Repeat: ghapi.Once})
	if e, ok := errors.AsType[*ghapi.HTTPError](err); !ok || e.Status != 502 || f.calls != 1 {
		t.Errorf("%v after %d calls, want GitHub's 502 after 1", err, f.calls)
	}
}

func TestRetryingTriesAgainA5xxOnly(t *testing.T) {
	f := &failing{status: 404}
	if _, err := (ghapi.Retrying{API: f, Pause: noPause}).Call(t.Context(), ghapi.Request{Method: "GET", Path: "x"}); err == nil || f.calls != 1 {
		t.Errorf("Call = %v after %d calls, want GitHub's 404 after 1", err, f.calls)
	}
}

func TestRetryingStopsPausingWhenTheContextIsDone(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	f := &failing{status: 503}
	start := time.Now()
	_, err := ghapi.Retrying{API: f}.Call(ctx, ghapi.Request{Method: "GET", Path: "x"})
	if !errors.Is(err, context.Canceled) || f.calls != 1 || time.Since(start) > time.Second {
		t.Errorf("Call = %v after %d calls and %s, want the context's error at once, after 1", err, f.calls, time.Since(start))
	}
}
