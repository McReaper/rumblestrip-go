package ci

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghactions"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
)

// Stacked is a pull request on another branch than the default one: Number
// of Repo, owner/name, from Head onto Base. Wait is how long Stack waits
// for it to be in a stack. Pause waits between reads, or returns the
// context's error once it is done; nil is ghapi.Sleep.
type Stacked struct {
	API        ghapi.API
	Repo       string
	Number     int
	Base, Head string
	Wait       time.Duration
	Pause      func(ctx context.Context, d time.Duration) error
}

// WHY: the agent stacks a pull request right after opening it, so the
// check reads its stack every five seconds while it waits.
const stackPause = 5 * time.Second

// Stack returns the number of the stack the pull request is in. GitHub
// moves a stack's pull request onto the default branch once the one below
// it merged; one outside a stack stays on a merged branch, and never
// merges. So one that is in none once Wait is over is a NoStack error,
// which says how to stack it. An error from GitHub stops here, so it never stands
// for a stack.
func (s Stacked) Stack(ctx context.Context) (int, error) {
	pause := s.Pause
	if pause == nil {
		pause = ghapi.Sleep
	}
	for read := 1; ; read++ {
		stack, err := s.read(ctx)
		if err != nil || stack > 0 {
			return stack, err
		}
		if time.Duration(read)*stackPause >= s.Wait {
			return 0, NoStack{Number: s.Number, Base: s.Base, Head: s.Head}
		}
		if err := pause(ctx, stackPause); err != nil {
			return 0, err
		}
	}
}

// NoStack is a pull request Stack found in no stack: Number, from Head
// onto Base.
type NoStack struct {
	Number     int
	Base, Head string
}

func (e NoStack) Error() string {
	return fmt.Sprintf("pull request #%d is on %s but in no stack: run gh stack link %s %s, naming first every pull request of the stack %s is in, if any, bottom to top", e.Number, e.Base, e.Base, e.Head, e.Base)
}

// Annotation is the workflow command that says how to stack it.
func (e NoStack) Annotation() string {
	return ghactions.Command("error", "Not in a stack", e.Error())
}

// Section is what the run's summary says of it, for the owner.
func (e NoStack) Section() string {
	return "### ❌ Not in a stack\n\nThis pull request goes into `" + e.Base + "`, not the default branch, and is in no stack: GitHub would never move it onto the default branch once the one below merged. The agent makes the two one stack.\n"
}

// WHY: only the 2026-03-10 API version gives a pull request's stack.
func (s Stacked) read(ctx context.Context) (int, error) {
	out, err := s.API.Call(ctx, ghapi.Request{Method: http.MethodGet, Path: fmt.Sprintf("repos/%s/pulls/%d", s.Repo, s.Number), Version: "2026-03-10"})
	if err != nil {
		return 0, fmt.Errorf("ci: pull request #%d: %w", s.Number, err)
	}
	var pr struct {
		Stack *struct {
			Number int `json:"number"`
		} `json:"stack"`
	}
	if err := json.Unmarshal(out, &pr); err != nil {
		return 0, fmt.Errorf("ci: pull request #%d: %w", s.Number, err)
	}
	if pr.Stack == nil {
		return 0, nil
	}
	return pr.Stack.Number, nil
}
