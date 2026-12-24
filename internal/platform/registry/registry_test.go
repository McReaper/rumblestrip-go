package registry_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/registry"
)

// WHY: the registry answers a public image's manifest only with the pull
// token it hands anyone; a tag it lacks is a 404, not an error.
func TestPublishedAsksWithThePullTokenAndTellsAMissingTag(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token" && r.URL.Query().Get("scope") == "repository:o/img:pull":
			if _, err := w.Write([]byte(`{"token": "t"}`)); err != nil {
				t.Error(err)
			}
		case r.Header.Get("Authorization") != "Bearer t":
			w.WriteHeader(http.StatusUnauthorized)
		case r.Method == http.MethodHead && r.URL.Path == "/v2/o/img/manifests/sha-1":
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c := registry.Client{Base: srv.URL, HTTP: srv.Client()}
	for tag, want := range map[string]bool{"sha-1": true, "sha-2": false} {
		got, err := c.Published(t.Context(), "o/img", tag)
		if err != nil || got != want {
			t.Errorf("Published(%s) = %v, %v, want %v", tag, got, err, want)
		}
	}
}
