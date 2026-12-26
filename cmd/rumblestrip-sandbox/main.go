// Command rumblestrip-sandbox runs a Rumblestrip candidate on the sandbox
// before the owner tags it, as whoever gh acts as:
//
//	go run ./cmd/rumblestrip-sandbox
//
// in a checkout of the candidate, once it is on main and ci.yml published
// its image. It opens a pull request that moves the sandbox's callers to
// it, waits for the run, and says what it saw and what is left for the
// owner. CI never runs it.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
	"github.com/McReaper/rumblestrip-go/internal/platform/git"
	"github.com/McReaper/rumblestrip-go/internal/platform/gomod"
	"github.com/McReaper/rumblestrip-go/internal/platform/registry"
	"github.com/McReaper/rumblestrip-go/internal/sandbox"
)

func main() {
	r, err := run(context.Background())
	var b strings.Builder
	for _, l := range r.Seen {
		fmt.Fprintln(&b, l)
	}
	for _, p := range r.Problems {
		fmt.Fprintln(&b, "FAIL", p)
	}
	if err != nil {
		fmt.Fprintln(&b, "rumblestrip-sandbox:", err)
	}
	if _, werr := os.Stdout.WriteString(b.String()); werr != nil || err != nil || len(r.Problems) > 0 {
		os.Exit(1)
	}
}

// WHY: the callers the check writes are those of the code it runs, so the
// candidate is the checkout's commit, with nothing changed.
func run(ctx context.Context) (sandbox.Report, error) {
	head, err := git.Run(ctx, ".", "rev-parse", "HEAD")
	if err != nil {
		return sandbox.Report{}, err
	}
	if changed, err := git.Run(ctx, ".", "status", "--porcelain", "--untracked-files=no"); err != nil || changed != "" {
		return sandbox.Report{}, errors.Join(err, errors.New("the checkout must be the candidate unchanged: commit or drop its changes"))
	}
	ghcr := registry.GHCR()
	return sandbox.Check{
		API: ghapi.Retrying{API: ghapi.GH{}},
		Published: func(ctx context.Context, tag string) (bool, error) {
			return ghcr.Published(ctx, "mcreaper/rumblestrip", tag)
		},
		Release: func(ctx context.Context, commit string) (string, error) {
			return gomod.Version(ctx, "github.com/McReaper/rumblestrip-go", commit)
		},
		Pause: time.Sleep,
		Tries: 90,
	}.Run(ctx, strings.TrimSpace(head))
}
