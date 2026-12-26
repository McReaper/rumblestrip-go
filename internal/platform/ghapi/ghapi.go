// Package ghapi calls GitHub's REST API through gh, as whoever gh acts as:
// the owner logged in, or the agent's App inside rumblestrip app exec.
package ghapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/platform/files"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// Request is one call to GitHub's REST API. Version is the API version it
// asks for, the default one when empty; the stacks API needs 2026-03-10.
// Repeat says whether Retrying may send it again.
type Request struct {
	Method  string
	Path    string
	Version string
	Body    []byte
	Repeat  Repeat
}

// Repeat says whether Retrying sends a request again once GitHub answered
// it with a 5xx. The zero value sends a GET or a PUT again, and no other
// method.
type Repeat int

// The other ways to send a request: Again sends it again whatever its
// method, as sent twice it does what it does once, as taking a label off
// or posting a status does. Once sends it once whatever its method, when
// GitHub may have done it, and what follows reads whether it did, as a
// merge.
const (
	Again Repeat = 1
	Once  Repeat = 2
)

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
	argv := []string{"gh", "api", "--include", "--method", r.Method, r.Path}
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
	return read(r, res)
}

// WHY: gh exits 1 on an error answer, with GitHub's body on stdout.
func read(r Request, res run.Output) ([]byte, error) {
	status, body, err := answer(res.Stdout)
	if res.Code != 0 {
		msg := strings.TrimSpace(string(res.Stderr) + string(body))
		err = &HTTPError{Status: status, Message: msg}
	}
	if err != nil {
		return nil, fmt.Errorf("gh api %s %s: %w", r.Method, r.Path, err)
	}
	return body, nil
}

// HTTPError is a call GitHub answered with an error: its HTTP status, 0 when
// gh got no answer, and what gh printed.
type HTTPError struct {
	Status  int
	Message string
}

func (e *HTTPError) Error() string {
	return e.Message
}

// WHY: gh api --include prints the answer's status line, its headers, an
// empty line, then its body, as HTTP has it. The status comes from that
// line, not from gh's message, whose words may change. Without a status
// line, gh got no answer: status 0, and out as it is.
func answer(out []byte) (int, []byte, error) {
	line, rest, _ := bytes.Cut(out, []byte("\n"))
	status := statusLine(string(line))
	if status == 0 {
		return 0, out, nil
	}
	for len(rest) > 0 {
		var header []byte
		header, rest, _ = bytes.Cut(rest, []byte("\n"))
		if len(bytes.TrimSpace(header)) == 0 {
			return status, rest, nil
		}
	}
	return status, nil, errors.New("the answer's headers have no end")
}

// WHY: a status line reads "HTTP/2.0 503 Service Unavailable"; any other
// line is no answer's, 0.
func statusLine(line string) int {
	proto, rest, _ := strings.Cut(line, " ")
	code, _, _ := strings.Cut(rest, " ")
	n, err := strconv.Atoi(code)
	if err != nil || !strings.HasPrefix(proto, "HTTP/") {
		return 0
	}
	return n
}

// Retrying calls API again when GitHub answers a GET or a PUT with a 5xx,
// which it does now and then, up to three tries, pausing longer each time;
// and any request whose Repeat says Again, but none that says Once.
// Pause waits, or returns the context's error once it is done; nil is
// Sleep.
//
// WHY: GitHub may have done what it answered with a 5xx. A GET or a PUT
// done twice leaves what one leaves; a POST done twice writes twice, a
// second comment say.
type Retrying struct {
	API   API
	Pause func(ctx context.Context, d time.Duration) error
}

// Call calls r through the API, and again on a 5xx answer to a GET or a
// PUT.
func (rt Retrying) Call(ctx context.Context, r Request) ([]byte, error) {
	pause := rt.Pause
	if pause == nil {
		pause = Sleep
	}
	out, err := rt.API.Call(ctx, r)
	for try := 1; try < 3 && retried(r, err); try++ {
		if perr := pause(ctx, time.Duration(try)*2*time.Second); perr != nil {
			return nil, fmt.Errorf("%w, and no more tries: %w", err, perr)
		}
		out, err = rt.API.Call(ctx, r)
	}
	return out, err
}

func retried(r Request, err error) bool {
	e, ok := errors.AsType[*HTTPError](err)
	return ok && e.Status >= 500 && r.Repeat != Once && (r.Repeat == Again || r.Method == http.MethodGet || r.Method == http.MethodPut)
}

// Sleep waits d, or until ctx is done, and returns ctx's error then.
func Sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-t.C:
		return nil
	}
}
