// Package ci takes the decisions an app's merge check takes on GitHub, in
// Go rather than in its workflow's shell: which gates judge a pull
// request, and whether it changes the CI. Each rumblestrip ci subcommand
// runs one, in Rumblestrip's image.
package ci

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/check"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
	"github.com/McReaper/rumblestrip-go/internal/update"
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

// Change is pull request Number of Repo, owner/name, as the run's event
// names it: Author opened it, Head is the commit the run judges, Base the
// commit of the branch it goes into. UpdatesBot is the caller's updates
// bot, if any.
type Change struct {
	Repo       string
	Number     int
	Author     string
	UpdatesBot string
	Head       string
	Base       string
}

// Plan is what CI runs on a change: whether it is a bot's dependency
// update alone, and why not when a bot opened it; the gates that judge it,
// each in a job; those the owner turned off; and whether it changes the
// CI, which Rumblestrip's App may not merge, so the owner does.
type Plan struct {
	Update bool
	Why    string
	Gates  []Gate
	Off    []Off
	CI     bool
}

// Planned reads c through api and says what CI runs on it. A bot's
// dependency update runs what shows the update works: the dependencies,
// the tests, the spec, and Rumblestrip's files, whose pins a move of
// Rumblestrip's keeps in step. A spec's change, to features/ alone, runs
// what judges the spec and its steps. A gate the owner turned off, in the
// base's gates.json so a change can't turn its own off, runs on neither.
// A change GitHub doesn't list whole may change the CI. An error from
// GitHub stops here, so it never stands for a plan.
func Planned(ctx context.Context, api ghapi.API, c Change) (Plan, error) {
	var p Plan
	var err error
	if c.byBot() {
		if p.Why, err = update.Check(ctx, api, update.PullRequest{Repo: c.Repo, Number: c.Number, Bot: c.Author, Head: c.Head}); err != nil {
			return Plan{}, err
		}
		p.Update = p.Why == ""
	}
	files, err := c.files(ctx, api)
	if err != nil {
		return Plan{}, err
	}
	off, err := c.turnedOff(ctx, api)
	if err != nil {
		return Plan{}, err
	}
	p.Gates, p.Off = pick(only(p.Update, files), off)
	p.CI = !files.whole || slices.ContainsFunc(files.paths, func(f string) bool { return strings.HasPrefix(f, ".github/workflows/") })
	return p, nil
}

// WHY: Dependabot's, Renovate's or the caller's updates bot's, and nothing
// else: no agent wrote it, so the gates that judge an agent's work stay
// out of it, once Rumblestrip read that it is the bot's update alone.
func (c Change) byBot() bool {
	switch c.Author {
	case "dependabot[bot]", "renovate[bot]":
		return true
	}
	return c.UpdatesBot != "" && c.Author == c.UpdatesBot
}

// WHY: the gates each kind of change runs, by ID; nil runs every one.
func only(update bool, files touched) func(Gate) bool {
	switch {
	case update:
		return func(g Gate) bool {
			return slices.Contains([]string{"dependencies", "go-test", "spec", "rumblestrip-files"}, g.ID)
		}
	case specAlone(files):
		return func(g Gate) bool {
			return strings.HasPrefix(g.ID, "golangci-lint-") || strings.HasPrefix(g.ID, "rumblestrip-vet-") ||
				slices.Contains([]string{"spec", "guard", "gitleaks", "title"}, g.ID)
		}
	}
	return nil
}

// WHY: a file moved into features/ from elsewhere is no spec's change.
func specAlone(files touched) bool {
	return files.whole && len(files.paths) > 0 && !slices.ContainsFunc(files.paths, func(f string) bool { return !strings.HasPrefix(f, "features/") })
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

// WHY: the paths a change touches, a renamed file's old one too, as
// GitHub names it, and whether GitHub listed them all: it lists at most
// 3,000 files of a pull request, and past that any file may hide.
type touched struct {
	paths []string
	whole bool
}

const maxFiles = 3000

func (c Change) files(ctx context.Context, api ghapi.API) (touched, error) {
	type file struct {
		Name     string `json:"filename"`
		Previous string `json:"previous_filename"`
	}
	all, err := pages[file](ctx, api, fmt.Sprintf("repos/%s/pulls/%d/files", c.Repo, c.Number))
	if err != nil {
		return touched{}, err
	}
	t := touched{whole: len(all) < maxFiles}
	for _, f := range all {
		t.paths = append(t.paths, f.Name)
		if f.Previous != "" {
			t.paths = append(t.paths, f.Previous)
		}
	}
	return t, nil
}

// WHY: GitHub lists a hundred at a time. The pages are read until one falls
// short, and an error from GitHub stops here, so it never stands for an
// empty list.
func pages[T any](ctx context.Context, api ghapi.API, path string) ([]T, error) {
	var all []T
	for n := 1; len(all) < maxFiles; n++ {
		out, err := api.Call(ctx, ghapi.Request{Method: http.MethodGet, Path: fmt.Sprintf("%s?per_page=100&page=%d", path, n)})
		if err != nil {
			return nil, fmt.Errorf("ci: %w", err)
		}
		var page []T
		if err := json.Unmarshal(out, &page); err != nil {
			return nil, fmt.Errorf("ci: read %s: %w", path, err)
		}
		all = append(all, page...)
		if len(page) < 100 {
			break
		}
	}
	return all, nil
}

// WHY: the base's gates.json, as GitHub's contents API gives a file: its
// content in base64. Only GitHub's 404 means the base has none; any other
// failure stops the plan rather than run with no gate off.
func (c Change) turnedOff(ctx context.Context, api ghapi.API) (map[string]string, error) {
	out, err := api.Call(ctx, ghapi.Request{Method: http.MethodGet, Path: fmt.Sprintf("repos/%s/contents/%s?ref=%s", c.Repo, check.OffFile, c.Base)})
	if e, ok := errors.AsType[*ghapi.HTTPError](err); ok && e.Status == http.StatusNotFound {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("ci: read the base's %s: %w", check.OffFile, err)
	}
	var file struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(out, &file); err != nil {
		return nil, fmt.Errorf("ci: read the base's %s: %w", check.OffFile, err)
	}
	data, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(file.Content, "\n", ""))
	if err != nil {
		return nil, fmt.Errorf("ci: read the base's %s: %w", check.OffFile, err)
	}
	return offGates(data)
}

// WHY: a gate the file names must exist and say why, as rumblestrip check
// has it, or a typo would leave a gate on.
func offGates(data []byte) (map[string]string, error) {
	var f struct {
		Off map[string]string `json:"off"`
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("ci: read the base's %s: %w", check.OffFile, err)
	}
	for id, why := range f.Off {
		if !slices.ContainsFunc(Gates(), func(g Gate) bool { return g.ID == id }) {
			return nil, fmt.Errorf("ci: the base's %s turns off %q, which is no gate", check.OffFile, id)
		}
		if strings.TrimSpace(why) == "" {
			return nil, fmt.Errorf("ci: the base's %s turns off %s without saying why", check.OffFile, id)
		}
	}
	return f.Off, nil
}
