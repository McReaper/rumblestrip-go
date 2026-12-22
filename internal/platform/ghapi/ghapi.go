// Package ghapi calls GitHub's REST API through gh, as whoever gh acts as:
// the owner logged in, or the agent's App inside rumblestrip app exec.
package ghapi

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/platform/files"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// Request is one call to GitHub's REST API. Version is the API version it
// asks for, the default one when empty; the stacks API needs 2026-03-10.
type Request struct {
	Method  string
	Path    string
	Version string
	Body    []byte
}

// API calls GitHub's REST API.
type API interface {
	Call(ctx context.Context, r Request) ([]byte, error)
}

// GH calls the API through gh. A path may hold gh's {owner} and {repo},
// which it fills from the repository the command runs in. Run starts gh,
// and a nil one runs it for real.
type GH struct {
	Run func(ctx context.Context, dir string, argv ...string) (run.Output, error)
}

// Call runs gh api with r; a body goes through a temporary file, so no
// command line carries it.
func (g GH) Call(ctx context.Context, r Request) (out []byte, err error) {
	argv := []string{"gh", "api", "--method", r.Method, r.Path}
	if r.Version != "" {
		argv = append(argv, "-H", "X-GitHub-Api-Version: "+r.Version)
	}
	if r.Body != nil {
		body, err := files.WriteTemp("rumblestrip-api-*.json", r.Body)
		if err != nil {
			return nil, fmt.Errorf("gh api: %w", err)
		}
		defer func() { err = errors.Join(err, os.Remove(body)) }()
		argv = append(argv, "--input", body)
	}
	start := g.Run
	if start == nil {
		start = run.Command
	}
	res, err := start(ctx, ".", argv...)
	if err != nil {
		return nil, err
	}
	if res.Code != 0 {
		msg := strings.TrimSpace(string(res.Stderr) + string(res.Stdout))
		return nil, fmt.Errorf("gh api %s %s: %w", r.Method, r.Path, &HTTPError{Status: status(msg), Message: msg})
	}
	return res.Stdout, nil
}

// HTTPError is a call GitHub answered with an error: its HTTP status, 0 when
// gh gave none, and what gh printed.
type HTTPError struct {
	Status  int
	Message string
}

func (e *HTTPError) Error() string {
	return e.Message
}

// WHY: gh ends an error's message with GitHub's status, "(HTTP 503)".
var httpStatus = regexp.MustCompile(`\(HTTP (\d{3})\)`)

func status(msg string) int {
	m := httpStatus.FindStringSubmatch(msg)
	if m == nil {
		return 0
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0
	}
	return n
}

// Retrying calls API again when GitHub answers 5xx, which it does now and
// then, up to three tries, pausing longer each time. Pause waits; nil sleeps.
type Retrying struct {
	API   API
	Pause func(time.Duration)
}

// Call calls r through the API, and again on a 5xx answer.
func (rt Retrying) Call(ctx context.Context, r Request) ([]byte, error) {
	pause := rt.Pause
	if pause == nil {
		pause = time.Sleep
	}
	var err error
	for try := range 3 {
		var out []byte
		out, err = rt.API.Call(ctx, r)
		if e, ok := errors.AsType[*HTTPError](err); !ok || e.Status < 500 {
			return out, err
		}
		if try < 2 {
			pause(time.Duration(try+1) * 2 * time.Second)
		}
	}
	return nil, err
}
