// Command rumblestrip-sandbox judges, as whoever gh acts as, the sandbox's
// pull request that moves it to a candidate: rumblestrip-sandbox <number>.
package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/pin"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
	"github.com/McReaper/rumblestrip-go/internal/platform/git"
	"github.com/McReaper/rumblestrip-go/internal/platform/registry"
	"github.com/McReaper/rumblestrip-go/internal/sandbox"
)

func main() {
	number, err := strconv.Atoi(strings.Join(os.Args[1:], " "))
	if len(os.Args) != 2 || err != nil || number < 1 || strconv.Itoa(number) != os.Args[1] {
		fmt.Fprintln(os.Stderr, "usage: go run ./cmd/rumblestrip-sandbox <pull request number>, a pull request of McReaper/rumblestrip-sandbox")
		os.Exit(2)
	}
	ghcr := registry.GHCR()
	published := func(ctx context.Context, tag string) (bool, error) {
		return ghcr.Published(ctx, pin.ImageRepository, tag)
	}
	at := func(ctx context.Context) (string, error) {
		out, err := git.Run(ctx, ".", "rev-parse", "HEAD")
		return strings.TrimSpace(out), err
	}
	r, err := sandbox.Check{API: ghapi.Retrying{API: ghapi.GH{}}, Published: published, At: at}.Run(context.Background(), number)
	for _, p := range r.Problems {
		r.Seen = append(r.Seen, "FAIL "+p)
	}
	if err != nil {
		r.Seen = append(r.Seen, "rumblestrip-sandbox: "+err.Error())
	}
	if _, werr := os.Stdout.WriteString(strings.Join(r.Seen, "\n") + "\n"); werr != nil || err != nil || len(r.Problems) > 0 {
		os.Exit(1)
	}
}
