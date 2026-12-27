package ci_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/ci"
)

// WHY: GitHub moves a pull request onto the default branch once the one
// below it merged only when both are a stack. The agent stacks it right
// after opening it, so the check reads the stack for a minute, then says
// how to stack it. A failed read never stands for a stack, nor for none.
func TestAPullRequestOnAnotherBranchIsInAStack(t *testing.T) {
	const pull = "GET repos/o/r/pulls/9 2026-03-10"
	stacked := `{"number": 9, "base": {"ref": "spec/x"}, "stack": {"id": 4228955, "number": 20, "position": 2, "size": 3}}`
	gh := newGitHub(t, map[string]string{pull: stacked})
	var pauses int
	s := ci.Stacked{API: gh, Repo: "o/r", Number: 9, Base: "spec/x", Head: "feat/x", Wait: time.Minute, Pause: func(context.Context, time.Duration) error { pauses++; return nil }}
	if n, err := s.Stack(t.Context()); n != 20 || err != nil || gh.calls[0].Version != "2026-03-10" {
		t.Errorf("in a stack: %d, %v, version %q", n, err, gh.calls[0].Version)
	}
	s.API = newGitHub(t, map[string]string{pull: `{"number": 9, "base": {"ref": "spec/x"}}`})
	var none ci.NoStack
	if _, err := s.Stack(t.Context()); !errors.As(err, &none) || pauses != 11 || !strings.Contains(err.Error(), "run gh stack link spec/x feat/x, naming first every pull request of the stack spec/x is in") {
		t.Errorf("in no stack: %v after %d pauses", err, pauses)
	}
	failing := newGitHub(t, map[string]string{})
	failing.status[pull] = 403
	s.API = failing
	if _, err := s.Stack(t.Context()); err == nil || errors.As(err, &none) {
		t.Errorf("GitHub's 403: %v, want GitHub's error", err)
	}
}

// WHY: a branch's name may hold a percent sign or a comma, which GitHub
// would read in the annotation as an escape or a property's end.
func TestNoStacksAnnotationEscapesTheBranchesNames(t *testing.T) {
	got := ci.NoStack{Number: 9, Base: "spec/100%", Head: "feat/x"}.Annotation()
	if want := "::error title=Not in a stack::pull request #9 is on spec/100%25 but in no stack: run gh stack link spec/100%25 feat/x, "; !strings.HasPrefix(got, want) || strings.Count(got, "\n") != 1 {
		t.Errorf("Annotation = %q, want it to start %q, on one line", got, want)
	}
}
