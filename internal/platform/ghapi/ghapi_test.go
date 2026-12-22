package ghapi_test

import (
	"context"
	"errors"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// WHY: gh says GitHub's status only in its message; Retrying needs it as a
// number, and a 5xx must read as one.
func TestCallReadsGitHubsStatusFromGhsMessage(t *testing.T) {
	gh := ghapi.GH{Run: func(context.Context, string, ...string) (run.Output, error) {
		return run.Output{Code: 1, Stderr: []byte("gh: No server is currently available to service your request. (HTTP 503)\n")}, nil
	}}
	_, err := gh.Call(t.Context(), ghapi.Request{Method: "GET", Path: "repos/o/r/issues/7/comments"})
	if e, ok := errors.AsType[*ghapi.HTTPError](err); !ok || e.Status != 503 {
		t.Errorf("Call = %v, want an HTTPError with status 503", err)
	}
}
