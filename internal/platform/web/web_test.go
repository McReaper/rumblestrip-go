package web_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/web"
)

// WHY: a status that isn't 2xx is the caller's to judge; Do reads it and
// the body alike, and no more of the body than MaxBody. The request goes
// with its headers and its body.
func TestDoSendsTheRequestAndReadsTheAnswerUpToItsLimit(t *testing.T) {
	big := bytes.Repeat([]byte("x"), web.MaxBody+10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, err := io.ReadAll(r.Body)
		if err != nil || string(got) != "the body" || r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer t" {
			t.Errorf("the server got %s %q, %q, %v", r.Method, got, r.Header.Get("Authorization"), err)
		}
		w.WriteHeader(http.StatusTeapot)
		if _, err := w.Write(big); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	r := web.Request{Method: http.MethodPost, URL: srv.URL, Header: http.Header{"Authorization": {"Bearer t"}}, Body: []byte("the body")}
	a, err := web.Do(t.Context(), srv.Client(), r)
	if err != nil || a.Status != http.StatusTeapot || len(a.Body) != web.MaxBody {
		t.Errorf("Do = %d, %d bytes, %v; want 418 and %d bytes", a.Status, len(a.Body), err, web.MaxBody)
	}
}

func TestDoSaysWhenThereIsNoAnswer(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	if _, err := web.Do(t.Context(), srv.Client(), web.Request{Method: http.MethodGet, URL: srv.URL}); err == nil {
		t.Error("Do on a closed server = nil, want an error")
	}
}
