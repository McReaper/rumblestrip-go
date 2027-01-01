// Package ci takes the decisions an app's merge check takes on GitHub, in
// Go rather than in its workflow's shell: which gates judge a pull
// request, and whether it changes the CI. Each rumblestrip ci subcommand
// runs one, in Rumblestrip's image.
package ci

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/check"
	"github.com/McReaper/rumblestrip-go/internal/guard"
)

// Gate is a gate CI runs in a job of its own: ID names it for rumblestrip
// check --only and the owner's gates.json, Title in the checks list.
type Gate struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Off is a gate the owner turned off, by its title, and why.
type Off struct {
	Title string `json:"title"`
	Why   string `json:"why"`
}

// Gates lists every gate CI runs, in order: rumblestrip check's, the
// title's, and mutation, which rumblestrip mutate runs.
func Gates() []Gate {
	var out []Gate
	for _, g := range check.Gates(check.Options{Title: "title"}) {
		out = append(out, Gate{ID: g.ID, Title: g.Title})
	}
	return append(out, Mutation())
}

// Mutation is the gate rumblestrip mutate runs.
func Mutation() Gate {
	return Gate{ID: "mutate", Title: "Mutation"}
}

// Change is a pull request, checked out at its head in Dir, as the run's
// event names it: Author opened it, Base is the commit of the branch it
// goes into. UpdatesBot is the caller's updates bot, if any.
type Change struct {
	Dir        string
	Author     string
	UpdatesBot string
	Base       string
}

// Plan is what CI runs on a change: whether a bot opened it; the gates
// that judge it, each in a job; those the owner turned off; and whether it
// changes the CI, which Rumblestrip's App may not merge, so the owner does.
type Plan struct {
	Update bool
	Gates  []Gate
	Off    []Off
	CI     bool
}

// Planned reads c with git and says what CI runs on it. A spec's change,
// to features/ alone, runs what judges the spec and its steps. A bot's
// runs every gate but the title's, which the bot writes. A gate the owner
// turned off, in the base's gates.json so a change can't turn its own off,
// never runs: the gates' jobs read that file the same way.
func Planned(ctx context.Context, c Change) (Plan, error) {
	p := Plan{Update: c.byBot()}
	files, err := c.files(ctx)
	if err != nil {
		return Plan{}, err
	}
	off, _, err := check.OffAt(ctx, c.Dir, c.Base)
	if err != nil {
		return Plan{}, fmt.Errorf("ci: %w", err)
	}
	p.Gates, p.Off = pick(only(p.Update, files), off)
	p.CI = slices.ContainsFunc(files, func(f string) bool { return strings.HasPrefix(f, ".github/workflows/") })
	return p, nil
}

// WHY: Dependabot's, Renovate's or the caller's updates bot's: its sheet
// is posted only when something waits for the owner.
func (c Change) byBot() bool {
	switch c.Author {
	case "dependabot[bot]", "renovate[bot]":
		return true
	}
	return c.UpdatesBot != "" && c.Author == c.UpdatesBot
}

// WHY: a spec's change runs what judges the spec, and a bot's every gate
// but the title's, which the bot writes, often past 72 letters; nil runs
// every gate.
func only(update bool, files []string) func(Gate) bool {
	switch {
	case specAlone(files):
		return func(g Gate) bool {
			return slices.Contains([]string{"golangci-lint", "rumblestrip-vet", "spec", "guard", "gitleaks", "title"}, g.ID)
		}
	case update:
		return func(g Gate) bool { return g.ID != "title" }
	}
	return nil
}

// WHY: a file moved into features/ from elsewhere is no spec's change.
func specAlone(files []string) bool {
	return len(files) > 0 && !slices.ContainsFunc(files, func(f string) bool { return !strings.HasPrefix(f, "features/") })
}

func pick(runs func(Gate) bool, off map[string]string) ([]Gate, []Off) {
	gates, offs := []Gate{}, []Off{}
	for _, g := range Gates() {
		switch {
		case off[g.ID] != "":
			offs = append(offs, Off{Title: g.Title, Why: off[g.ID]})
		case runs == nil || runs(g):
			gates = append(gates, g)
		}
	}
	return gates, offs
}

// WHY: the paths a change touches, a renamed file's old one too, as the
// guard's diff reads them.
func (c Change) files(ctx context.Context) ([]string, error) {
	d, err := guard.Read(ctx, c.Dir, c.Base)
	if err != nil {
		return nil, fmt.Errorf("ci: %w", err)
	}
	var paths []string
	for _, f := range d.Files {
		paths = append(paths, f.Path)
		if f.OldPath != "" {
			paths = append(paths, f.OldPath)
		}
	}
	return paths, nil
}
