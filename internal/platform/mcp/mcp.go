// Package mcp asks a Model Context Protocol server, speaking it on its
// standard input and output, for its tools, as any MCP client would.
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// Tool is one tool as the server lists it: the name agents call it by, its
// description, the schemas of its arguments and of its result, and what it
// says it does.
type Tool struct {
	Name         string         `json:"name"`
	Description  string         `json:"description,omitempty"`
	InputSchema  map[string]any `json:"inputSchema"`
	OutputSchema map[string]any `json:"outputSchema,omitempty"`
	Annotations  *Annotations   `json:"annotations,omitempty"`
}

// Annotations are the hints a tool gives of its effect. A hint left out
// takes the protocol's default: a tool that writes, and may destroy.
type Annotations struct {
	ReadOnlyHint    bool  `json:"readOnlyHint"`
	DestructiveHint *bool `json:"destructiveHint"`
}

// WHY: the version every server of the last two years answers, as clients
// still ask it: one that speaks only newer ones answers with its own.
const version = "2025-06-18"

// Tools starts c, a server, and returns the tools it lists. A server that
// fails to start, stops or answers no list within c's deadline is an
// error, which ends with the last line it wrote on its standard error.
func Tools(ctx context.Context, c run.Cmd) ([]Tool, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("make the server's input: %w", err)
	}
	outR, outW := io.Pipe()
	var stderr bytes.Buffer
	c.Stdin, c.Stdout, c.Stderr = inR, outW, &stderr
	done := make(chan error, 1)
	go server{c, inR, outW}.run(ctx, done)
	tools, err := list(&conversation{enc: json.NewEncoder(inW), dec: json.NewDecoder(outR)})
	if err == nil {
		stop()
	}
	closed := inW.Close()
	_, drained := io.Copy(io.Discard, outR)
	if stopped := errors.Join(<-done, drained, closed); err != nil && stopped != nil {
		err = fmt.Errorf("it stopped before it listed them: %w", stopped)
	}
	if err != nil {
		return nil, fmt.Errorf("%w%s", err, said(stderr.String()))
	}
	return tools, nil
}

// WHY: the server runs beside the conversation, its input a pipe of the
// system's, which it reads itself: exec copies nothing in, so nothing
// waits on the conversation for the server to stop. Once it stops, the
// conversation hears the end of what it wrote.
type server struct {
	cmd run.Cmd
	in  *os.File
	out *io.PipeWriter
}

func (s server) run(ctx context.Context, done chan<- error) {
	code, err := run.Attached(ctx, s.cmd)
	if err == nil && code != 0 {
		err = fmt.Errorf("exit %d", code)
	}
	s.out.CloseWithError(io.EOF)
	done <- errors.Join(err, s.in.Close())
}

func said(stderr string) string {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
		return "; it said " + last
	}
	return ""
}

// WHY: initialize, then the notification that the client is ready, then
// each page of the list: the exchange every MCP client opens with.
func list(c *conversation) ([]Tool, error) {
	hello := map[string]any{"protocolVersion": version, "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "rumblestrip", "version": "0"}}
	if err := c.call("initialize", hello, &json.RawMessage{}); err != nil {
		return nil, err
	}
	if err := c.enc.Encode(request{JSONRPC: "2.0", Method: "notifications/initialized"}); err != nil {
		return nil, fmt.Errorf("tell the server the client is ready: %w", err)
	}
	var tools []Tool
	params := map[string]any{}
	for {
		var page struct {
			Tools      []Tool `json:"tools"`
			NextCursor string `json:"nextCursor"`
		}
		if err := c.call("tools/list", params, &page); err != nil {
			return nil, err
		}
		tools = append(tools, page.Tools...)
		if page.NextCursor == "" {
			return tools, nil
		}
		params = map[string]any{"cursor": page.NextCursor}
	}
}

type request struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type response struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// WHY: requests go one at a time, each id the next number. What else the
// server writes meanwhile, its requests and notifications, is passed over.
type conversation struct {
	enc  *json.Encoder
	dec  *json.Decoder
	last int
}

func (c *conversation) call(method string, params, result any) error {
	c.last++
	if err := c.enc.Encode(request{JSONRPC: "2.0", ID: c.last, Method: method, Params: params}); err != nil {
		return fmt.Errorf("send %s: %w", method, err)
	}
	r, err := c.answer()
	switch {
	case err != nil:
		return fmt.Errorf("the server answered no %s: %w", method, err)
	case r.Error != nil:
		return fmt.Errorf("the server refused %s: %s", method, r.Error.Message)
	}
	if err := json.Unmarshal(r.Result, result); err != nil {
		return fmt.Errorf("read the server's answer to %s: %w", method, err)
	}
	return nil
}

func (c *conversation) answer() (response, error) {
	for {
		var r response
		if err := c.dec.Decode(&r); err != nil {
			return response{}, err
		}
		if r.Method == "" && string(r.ID) == strconv.Itoa(c.last) {
			return r, nil
		}
	}
}
