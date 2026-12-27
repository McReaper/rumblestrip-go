package initrepo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghapp"
)

// NewApp is the agent's App init creates: its name, unique on GitHub, and
// the organization it is for, the owner's account when empty.
type NewApp struct {
	Name string
	Org  string
}

// CreateApp creates the App from Rumblestrip's manifest, through the
// owner's browser, and keeps its key on this machine. out tells the owner
// which page to open, and where the key is.
//
// WHY: GitHub's manifest flow ends in a redirect to a page of the owner's
// machine carrying a one-time code; a local server serves the form that
// starts it and takes the code back, so the private key goes from GitHub
// to the owner's disk and nowhere else.
func CreateApp(ctx context.Context, out io.Writer, o NewApp) (ghapp.Created, error) {
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return ghapp.Created{}, fmt.Errorf("rumblestrip init app: %w", err)
	}
	base := "http://" + l.Addr().String()
	manifest, err := Manifest(o.Name, base+"/created")
	if err != nil {
		return ghapp.Created{}, errors.Join(err, l.Close())
	}
	if _, err := fmt.Fprintf(out, "Open %s in your browser, and create the agent's App on GitHub.\n", base); err != nil {
		return ghapp.Created{}, errors.Join(err, l.Close())
	}
	app, err := serveUntilCreated(ctx, l, appHandler(manifest, o.Org))
	if app.Slug == "" {
		return app, errors.Join(errors.New("rumblestrip init app: no App was created"), err)
	}
	return app, errors.Join(err, saveApp(out, app))
}

// WHY: the server lives until GitHub's redirect brings the App back, the
// owner gives up (the context), or a quarter of an hour passes.
func serveUntilCreated(ctx context.Context, l net.Listener, h func(chan<- ghapp.Created) http.Handler) (ghapp.Created, error) {
	created := make(chan ghapp.Created, 1)
	srv := &http.Server{Handler: h(created), ReadHeaderTimeout: 10 * time.Second}
	var serveErr error
	var wg sync.WaitGroup
	wg.Go(func() {
		if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
			serveErr = err
		}
	})
	var app ghapp.Created
	select {
	case app = <-created:
	case <-ctx.Done():
	case <-time.After(15 * time.Minute):
	}
	err := srv.Shutdown(context.WithoutCancel(ctx))
	wg.Wait()
	return app, errors.Join(err, serveErr)
}

func appHandler(manifest []byte, org string) func(chan<- ghapp.Created) http.Handler {
	return func(created chan<- ghapp.Created) http.Handler {
		return appMux(manifest, org, created)
	}
}

func appMux(manifest []byte, org string, created chan<- ghapp.Created) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		if err := Form(w, NewAppURL(org), manifest); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	})
	mux.HandleFunc("GET /created", func(w http.ResponseWriter, r *http.Request) {
		ex := ghapp.Exchanger{Client: &http.Client{Timeout: 30 * time.Second}, BaseURL: "https://api.github.com"}
		app, err := ex.Exchange(r.Context(), r.URL.Query().Get("code"))
		if err != nil {
			http.Error(w, "rumblestrip init app: "+err.Error(), http.StatusBadGateway)
			return
		}
		select {
		case created <- app:
		default:
		}
		if _, err := io.WriteString(w, "The App is created: go back to your terminal.\n"); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	})
	return mux
}

// WHY: the key goes beside the user's other configuration, readable by them
// alone, never into a repository: a repository names the App by its
// Client ID, and the machine finds the key by it.
func saveApp(out io.Writer, app ghapp.Created) error {
	config, err := os.UserConfigDir()
	if err != nil {
		return fmt.Errorf("rumblestrip init app: %w", err)
	}
	key, err := ghapp.SaveKey(config, app.ClientID, []byte(app.PEM))
	if err != nil {
		return fmt.Errorf("rumblestrip init app: %w", err)
	}
	_, err = fmt.Fprintf(out, "The App %s is created (id %d, Client ID %s). Its private key: %s\n", app.Slug, app.ID, app.ClientID, key)
	return err
}

// WHY: one App acting in every repository of its owner is the usual setup:
// the App the repository already names stays, and otherwise the one whose
// key this machine keeps is the one. With several, the owner says which.
func appToName(ctx context.Context, given string) (string, error) {
	if given != "" {
		return given, nil
	}
	if id, err := ghapp.NamedApp(ctx); err == nil || !errors.Is(err, ghapp.ErrNoApp) {
		return id, err
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("the App's key: %w", err)
	}
	ids, err := ghapp.MachineApps(config)
	if err != nil || len(ids) < 2 {
		return strings.Join(ids, ""), err
	}
	return "", fmt.Errorf("this machine keeps the keys of several Apps, %s: name the one the agent acts as here with --client-id", strings.Join(ids, ", "))
}
