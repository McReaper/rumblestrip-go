// Package web sends Rumblestrip's HTTP requests and reads their answers.
package web

import (
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
)

// Request is an HTTP request to send: its method, its URL, its headers,
// and its body, nil for none.
type Request struct {
	Method string
	URL    string
	Header http.Header
	Body   []byte
}

// Answer is a server's answer: its status code and its body, up to MaxBody
// bytes of it.
type Answer struct {
	Status int
	Body   []byte
}

// MaxBody is the most of an answer's body Do reads.
const MaxBody = 1 << 20

// Do sends r through c and reads the answer. It returns an error when the
// request got no answer, or the answer couldn't be read.
func Do(ctx context.Context, c *http.Client, r Request) (Answer, error) {
	body := io.Reader(http.NoBody)
	if r.Body != nil {
		body = bytes.NewReader(r.Body)
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, r.URL, body)
	if err != nil {
		return Answer{}, err
	}
	maps.Copy(req.Header, r.Header)
	resp, err := c.Do(req)
	if err != nil {
		return Answer{}, err
	}
	// WHY: Do answers whenever err is nil, but Nil safety can't see it.
	if resp == nil {
		return Answer{}, errors.New(r.Method + " " + req.URL.Redacted() + ": no answer")
	}
	data, rerr := io.ReadAll(io.LimitReader(resp.Body, MaxBody))
	return Answer{Status: resp.StatusCode, Body: data}, errors.Join(rerr, resp.Body.Close())
}
