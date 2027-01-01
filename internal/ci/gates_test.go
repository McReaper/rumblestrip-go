package ci_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/McReaper/rumblestrip-go/internal/check"
	"github.com/McReaper/rumblestrip-go/internal/ci"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
	"github.com/McReaper/rumblestrip-go/internal/platform/git"
)

// WHY: the fake answers each call by its method, path and API version, if
// any, from answers, or fails it with GitHub's status; a call it has no answer for fails the
// test, so a test routes every call the code makes. It records each call.
type fakeGitHub struct {
	t       *testing.T
	answers map[string]string
	status  map[string]int
	calls   []ghapi.Request
}

func newGitHub(t *testing.T, answers map[string]string) *fakeGitHub {
	t.Helper()
	return &fakeGitHub{t: t, answers: answers, status: map[string]int{}}
}

func (f *fakeGitHub) Call(_ context.Context, r ghapi.Request) ([]byte, error) {
	f.calls = append(f.calls, r)
	key := strings.TrimSpace(r.Method + " " + r.Path + " " + r.Version)
	if status, ok := f.status[key]; ok {
		return nil, fmt.Errorf("gh api: %w", &ghapi.HTTPError{Status: status, Message: fmt.Sprintf("down (HTTP %d)", status)})
	}
	answer, ok := f.answers[key]
	if !ok {
		f.t.Errorf("no answer to %s", key)
		return nil, fmt.Errorf("gh api: %w", &ghapi.HTTPError{Status: 0, Message: "no answer"})
	}
	return []byte(answer), nil
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// WHY: a pull request: who opened it, the base's gates.json if off says
// one, and the files it changes, a name "a->b" renaming a to b.
type pr struct {
	author, off string
	names       []string
}

// WHY: the pull request as the first job checks it out, at its head: the
// base's files, then the change's on top.
func (c pr) checkout(t *testing.T) ci.Change {
	t.Helper()
	author, off, names := c.author, c.off, c.names
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		out, err := git.Run(t.Context(), dir, append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}
	write := func(name, text string) {
		t.Helper()
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "-q")
	write("README.md", "notes\n")
	if off != "" {
		write(check.OffFile, off)
	}
	for _, n := range names {
		from, _, _ := strings.Cut(n, "->")
		write(from, "package x // "+from+"\n")
	}
	run("add", "-A")
	run("commit", "-q", "-m", "base")
	base := run("rev-parse", "HEAD")
	for _, n := range names {
		if from, to, renamed := strings.Cut(n, "->"); renamed {
			write(to, "")
			run("mv", "-f", from, to)
		} else {
			write(n, "package x // "+n+", changed\n")
		}
	}
	run("add", "-A")
	run("commit", "-q", "--allow-empty", "-m", "the change")
	return ci.Change{Dir: dir, Author: author, UpdatesBot: "octo-updates[bot]", Base: base}
}

func planned(t *testing.T, c ci.Change) ci.Plan {
	t.Helper()
	p, err := ci.Planned(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func ids(gates []ci.Gate) []string {
	out := make([]string, 0, len(gates))
	for _, g := range gates {
		out = append(out, g.ID)
	}
	return out
}

// WHY: every gate rumblestrip check runs, the title's and mutation run in
// CI, each in a job named as the check names it, and nothing else.
func TestCIRunsEveryGateOfCheckAndMutation(t *testing.T) {
	var want []ci.Gate
	for _, g := range check.Gates(check.Options{Title: "t"}) {
		want = append(want, ci.Gate{ID: g.ID, Title: g.Title})
	}
	want = append(want, ci.Gate{ID: "mutate", Title: "Mutation"})
	if diff := cmp.Diff(want, ci.Gates()); diff != "" {
		t.Errorf("ci.Gates() (-want +got):\n%s", diff)
	}
}

// WHY: a spec's change, to features/ alone, runs what judges the spec and
// its steps. A file renamed into features/ is named by its old path too,
// so that is no spec's change; nor is one that changes no file.
func TestASpecsChangeRunsOnlyWhatJudgesTheSpec(t *testing.T) {
	spec := []string{"golangci-lint", "rumblestrip-vet", "spec", "guard", "gitleaks", "title"}
	all := ids(ci.Gates())
	for names, want := range map[string][]string{
		"features/notes.feature features/notes_test.go":        spec,
		"features/notes.feature internal/notes/notes.go":       all,
		"internal/notes/notes_test.go->features/notes_test.go": all,
		"": all,
	} {
		p := planned(t, pr{author: "octo", names: strings.Fields(names)}.checkout(t))
		if !slices.Equal(ids(p.Gates), want) || p.Update {
			t.Errorf("a change to %q: %v, update %v; want %v", names, ids(p.Gates), p.Update, want)
		}
	}
}

// WHY: a bot's pull request runs every gate but the title's, which the
// bot writes, and is marked as the bot's.
func TestABotsPullRequestRunsEveryGateButTheTitles(t *testing.T) {
	for author, update := range map[string]bool{"dependabot[bot]": true, "renovate[bot]": true, "octo-updates[bot]": true, "octo": false} {
		want := len(ci.Gates())
		if update {
			want--
		}
		p := planned(t, pr{author: author, names: []string{"go.mod"}}.checkout(t))
		if slices.Contains(ids(p.Gates), "title") == update || len(p.Gates) != want || p.Update != update {
			t.Errorf("%s: %v, update %v; want every gate but the title's for a bot, update %v", author, ids(p.Gates), p.Update, update)
		}
	}
}

// WHY: the owner turns gates off in the base's gates.json, so a change
// can't turn off the gate that would fail it. Each one off gets no job,
// and is listed apart, with why, so off never passes for green.
func TestAGateTheOwnerTurnedOffGetsNoJob(t *testing.T) {
	p := planned(t, pr{author: "octo", off: `{"off": {"go-arch-lint": "Rumblestrip is laid out by command", "mutate": "the proofs are elsewhere"}}`, names: []string{"internal/notes/notes.go"}}.checkout(t))
	want := []ci.Off{{Title: "Architecture", Why: "Rumblestrip is laid out by command"}, {Title: "Mutation", Why: "the proofs are elsewhere"}}
	if slices.Contains(ids(p.Gates), "go-arch-lint") || len(p.Gates) != len(ci.Gates())-2 || !slices.Equal(p.Off, want) {
		t.Errorf("%v, off %v; want every gate but two, and off %v", ids(p.Gates), p.Off, want)
	}
}

// WHY: the plan reads the base's gates.json as the gates' jobs do: what
// this Rumblestrip can't read in it, a gate it doesn't know, no why or no
// JSON, turns no gate off, so a typo never leaves one off. A base git
// can't find stops the plan.
func TestWhatTheBasesOffFileCantSayTurnsNoGateOff(t *testing.T) {
	for name, off := range map[string]string{
		"no such gate": `{"off": {"lint": "why"}}`,
		"no why":       `{"off": {"docs": " "}}`,
		"not JSON":     `off: docs`,
	} {
		if p := planned(t, pr{author: "octo", off: off, names: []string{"internal/notes/notes.go"}}.checkout(t)); len(p.Gates) != len(ci.Gates()) || len(p.Off) != 0 {
			t.Errorf("%s: %v, off %v; want every gate", name, ids(p.Gates), p.Off)
		}
	}
	c := pr{author: "octo", names: []string{"internal/notes/notes.go"}}.checkout(t)
	c.Base = strings.Repeat("ab", 20)
	if p, err := ci.Planned(t.Context(), c); err == nil {
		t.Errorf("a base git can't find: %v, want an error", p)
	}
}

// WHY: a change to the workflows is the owner's to merge, as Rumblestrip's
// App may not change the CI, a renamed file's old path included.
func TestAChangeToTheWorkflowsChangesTheCI(t *testing.T) {
	for names, want := range map[string]bool{
		"internal/notes/notes.go":                  false,
		"go.mod .github/workflows/rumblestrip.yml": true,
		".github/workflows/ci.yml->ci/ci.yml":      true,
	} {
		if p := planned(t, pr{author: "octo", names: strings.Fields(names)}.checkout(t)); p.CI != want {
			t.Errorf("%s: changes the CI %v, want %v", names, p.CI, want)
		}
	}
}
