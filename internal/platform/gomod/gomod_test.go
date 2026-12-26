package gomod_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/platform/gomod"
)

// WHY: Rumblestrip depends on go-cmp, so the module cache holds it; with the
// proxy off, the test reads the cache and needs no network.
func TestCommitReturnsTheCommitAVersionNames(t *testing.T) {
	t.Setenv("GOPROXY", "off")
	got, err := gomod.Commit(t.Context(), "github.com/google/go-cmp", "v0.7.0")
	if err != nil || got != "9b12f366a942ebc7254abc7f32ca05068b455fb7" {
		t.Errorf("Commit = %q, %v; want go-cmp v0.7.0's commit", got, err)
	}
}

func TestCommitSaysWhichModuleItCouldntFetch(t *testing.T) {
	t.Setenv("GOPROXY", "off")
	_, err := gomod.Commit(t.Context(), "example.com/nowhere", "v1.0.0")
	if err == nil || !strings.Contains(err.Error(), "example.com/nowhere@v1.0.0") {
		t.Errorf("err = %v, want the module named", err)
	}
}

// WHY: the image is built before a tag names its commit, and the module
// proxy gives the commit's tag. A fake proxy answers as proxy.golang.org
// does, into a module cache of the test's own, with the checksum database
// off. The test runs in a module whose toolchain no one can download, and
// so does the temporary directory: the go command doesn't switch to it.
func TestVersionGivesTheTagOfACommit(t *testing.T) {
	const rev = "3832a0c6d24a0f1bf9b594015fa6a58e6f8e4e3b"
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answers := map[string]string{
			"/example.com/m/@v/" + rev + ".info": `{"Version":"v1.2.0","Time":"2026-12-24T10:45:41Z"}`,
			"/example.com/m/@v/v1.2.0.mod":       "module example.com/m\n",
		}
		if body, ok := answers[r.URL.Path]; ok {
			if _, err := io.WriteString(w, body); err != nil {
				t.Error(err)
			}
			return
		}
		http.NotFound(w, r)
	}))
	defer proxy.Close()
	inModule(t, proxy.URL)
	if got, err := gomod.Version(t.Context(), "example.com/m", rev); err != nil || got != "v1.2.0" {
		t.Errorf("Version = %q, %v; want the commit's tag, v1.2.0", got, err)
	}
}

// WHY: the release must not wait on a proxy that doesn't answer: the
// caller's deadline stops the go command, and the error says so.
func TestVersionSaysTheDeadlinePassed(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer proxy.Close()
	inModule(t, proxy.URL)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if _, err := gomod.Version(ctx, "example.com/m", "3832a0c"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want the deadline named", err)
	}
}

// WHY: the test's module, its temporary directory inside it, asks the
// proxy at url. Its go line is old enough for any local toolchain.
func inModule(t *testing.T, url string) {
	t.Helper()
	app := t.TempDir()
	if err := os.Mkdir(filepath.Join(app, "tmp"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "go.mod"), []byte("module app\n\ngo 1.21\n\ntoolchain go1.99.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(app)
	t.Setenv("TMPDIR", filepath.Join(app, "tmp"))
	t.Setenv("GOPROXY", url)
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOMODCACHE", t.TempDir())
}

func TestVersionSaysWhichModuleItCouldntAsk(t *testing.T) {
	t.Setenv("GOPROXY", "off")
	_, err := gomod.Version(t.Context(), "example.com/nowhere", "3832a0c")
	if err == nil || !strings.Contains(err.Error(), "example.com/nowhere@3832a0c") {
		t.Errorf("err = %v, want the module named", err)
	}
}
