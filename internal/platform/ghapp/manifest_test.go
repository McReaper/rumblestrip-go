package ghapp_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghapp"
)

func TestExchangeTradesTheCodeForTheAppAndItsKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/app-manifests/abc/conversions" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusCreated)
		if _, err := w.Write([]byte(`{"id": 42, "slug": "notes-agent", "client_id": "Iv1", "pem": "KEY"}`)); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	ex := ghapp.Exchanger{Client: srv.Client(), BaseURL: srv.URL}
	app, err := ex.Exchange(t.Context(), "abc")
	if err != nil || app != (ghapp.Created{ID: 42, Slug: "notes-agent", ClientID: "Iv1", PEM: "KEY"}) {
		t.Errorf("Exchange = %+v, %v", app, err)
	}
	if _, err := ex.Exchange(t.Context(), "expired"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("an expired code: %v", err)
	}
}
