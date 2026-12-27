package ci_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/McReaper/rumblestrip-go/internal/check"
	"github.com/McReaper/rumblestrip-go/internal/ci"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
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

const (
	filesPath = "GET repos/o/r/pulls/7/files?per_page=100&page=1"
	offPath   = "GET repos/o/r/contents/.rumblestrip/gates.json?ref=b1"
)

// WHY: GitHub's contents API gives a file in base64, in lines of 60
// characters.
func contents(t *testing.T, text string) string {
	t.Helper()
	encoded := base64.StdEncoding.EncodeToString([]byte(text))
	var lines strings.Builder
	for ; len(encoded) > 60; encoded = encoded[60:] {
		lines.WriteString(encoded[:60] + "\n")
	}
	lines.WriteString(encoded + "\n")
	return jsonOf(t, map[string]string{"type": "file", "encoding": "base64", "content": lines.String()})
}

func files(t *testing.T, names ...string) string {
	t.Helper()
	fs := make([]map[string]string, 0, len(names))
	for _, n := range names {
		from, to, renamed := strings.Cut(n, "->")
		if !renamed {
			fs = append(fs, map[string]string{"filename": n, "status": "modified"})
			continue
		}
		fs = append(fs, map[string]string{"filename": to, "previous_filename": from, "status": "renamed"})
	}
	return jsonOf(t, fs)
}

func change(author string) ci.Change {
	return ci.Change{Repo: "o/r", Number: 7, Author: author, UpdatesBot: "octo-updates[bot]", Head: "h1", Base: "b1"}
}

func ids(gates []ci.Gate) []string {
	out := make([]string, 0, len(gates))
	for _, g := range gates {
		out = append(out, g.ID)
	}
	return out
}

func noOff(gh *fakeGitHub) *fakeGitHub {
	gh.status[offPath] = 404
	return gh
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
// its steps; GitHub names a file renamed into features/ by its old path
// too, so that is no spec's change; nor is one GitHub lists no file of.
func TestASpecsChangeRunsOnlyWhatJudgesTheSpec(t *testing.T) {
	spec := []string{"golangci-lint-linux", "rumblestrip-vet-linux", "golangci-lint-windows", "rumblestrip-vet-windows", "spec", "guard", "gitleaks", "title"}
	all := ids(ci.Gates())
	for names, want := range map[string][]string{
		"features/notes.feature features/notes_test.go":        spec,
		"features/notes.feature internal/notes/notes.go":       all,
		"internal/notes/notes_test.go->features/notes_test.go": all,
		"": all,
	} {
		gh := noOff(newGitHub(t, map[string]string{filesPath: files(t, strings.Fields(names)...)}))
		p, err := ci.Planned(t.Context(), gh, change("octo"))
		if err != nil || !slices.Equal(ids(p.Gates), want) || p.Update {
			t.Errorf("a change to %q: %v, update %v, %v; want %v", names, ids(p.Gates), p.Update, err, want)
		}
	}
}

// WHY: GitHub lists a pull request's files a hundred at a time: a file
// outside features/ on the second page makes it no spec's change.
func TestEveryPageOfFilesIsRead(t *testing.T) {
	names := make([]string, 0, 100)
	for i := range 100 {
		names = append(names, fmt.Sprintf("features/n%d.feature", i))
	}
	gh := noOff(newGitHub(t, map[string]string{
		filesPath: files(t, names...),
		"GET repos/o/r/pulls/7/files?per_page=100&page=2": files(t, "internal/notes/notes.go"),
	}))
	if p, err := ci.Planned(t.Context(), gh, change("octo")); err != nil || len(p.Gates) != len(ci.Gates()) {
		t.Errorf("%v, %v; want every gate", ids(p.Gates), err)
	}
}

func commits(t *testing.T, author string) string {
	t.Helper()
	return jsonOf(t, []map[string]any{{
		"sha": "h1", "author": map[string]string{"login": author}, "committer": map[string]string{"login": "web-flow"},
		"commit": map[string]any{"verification": map[string]bool{"verified": true}},
	}})
}

// WHY: a bot's dependency update runs what shows the update works, once
// Rumblestrip read that the bot's commits change go.mod and go.sum alone;
// Rumblestrip asks GitHub about the commits of a bot's pull request only.
func TestABotsDependencyUpdateRunsWhatShowsItWorks(t *testing.T) {
	update := []string{"dependencies", "go-test", "spec", "rumblestrip-files"}
	for _, c := range []struct {
		author, files string
		want          []string
		why           string
	}{
		{"dependabot[bot]", "go.mod go.sum", update, ""},
		{"renovate[bot]", "go.mod", update, ""},
		{"octo-updates[bot]", "template/go.sum", update, ""},
		{"dependabot[bot]", "go.mod internal/notes/notes.go", ids(ci.Gates()), "internal/notes/notes.go (modified) is neither"},
		{"octo", "go.mod", ids(ci.Gates()), ""},
	} {
		gh := noOff(newGitHub(t, map[string]string{filesPath: files(t, strings.Fields(c.files)...)}))
		if c.author != "octo" {
			gh.answers["GET repos/o/r/pulls/7/commits?per_page=100&page=1"] = commits(t, c.author)
		}
		p, err := ci.Planned(t.Context(), gh, change(c.author))
		if err != nil || !slices.Equal(ids(p.Gates), c.want) || p.Update != (c.why == "" && c.author != "octo") || !strings.Contains(p.Why, c.why) {
			t.Errorf("%s on %s: %v, update %v, why %q, %v; want %v, why %q", c.author, c.files, ids(p.Gates), p.Update, p.Why, err, c.want, c.why)
		}
	}
}

// WHY: the owner turns gates off in the base's gates.json, so a change
// can't turn off the gate that would fail it. Each one off gets no job,
// and is listed apart, with why, so off never passes for green.
func TestAGateTheOwnerTurnedOffGetsNoJob(t *testing.T) {
	gh := newGitHub(t, map[string]string{
		filesPath: files(t, "internal/notes/notes.go"),
		offPath:   contents(t, `{"off": {"go-arch-lint": "Rumblestrip is laid out by command", "mutate": "the proofs are elsewhere"}}`),
	})
	p, err := ci.Planned(t.Context(), gh, change("octo"))
	want := []ci.Off{{Title: "Architecture", Why: "Rumblestrip is laid out by command"}, {Title: "Mutation", Why: "the proofs are elsewhere"}}
	if err != nil || slices.Contains(ids(p.Gates), "go-arch-lint") || len(p.Gates) != len(ci.Gates())-2 || !slices.Equal(p.Off, want) {
		t.Errorf("%v, off %v, %v; want every gate but two, and off %v", ids(p.Gates), p.Off, err, want)
	}
}

// WHY: only GitHub's 404 says the base has no gates.json. Any other
// failure, or a file that names no gate or says no why, stops the plan:
// it never runs with no gate off, nor with a typo leaving one on.
func TestThePlanStopsWhenTheOffFileCantBeRead(t *testing.T) {
	for name, set := range map[string]func(*fakeGitHub){
		"GitHub's 503":       func(gh *fakeGitHub) { gh.status[offPath] = 503 },
		"no such gate":       func(gh *fakeGitHub) { gh.answers[offPath] = contents(t, `{"off": {"lint": "why"}}`) },
		"no why":             func(gh *fakeGitHub) { gh.answers[offPath] = contents(t, `{"off": {"docs": " "}}`) },
		"not JSON":           func(gh *fakeGitHub) { gh.answers[offPath] = contents(t, `off: docs`) },
		"the files' failure": func(gh *fakeGitHub) { gh.status[filesPath] = 502 },
	} {
		gh := newGitHub(t, map[string]string{filesPath: files(t, "internal/notes/notes.go")})
		set(gh)
		if p, err := ci.Planned(t.Context(), gh, change("octo")); err == nil {
			t.Errorf("%s: %v, want an error", name, p)
		}
	}
}

// WHY: a change to the workflows is the owner's to merge, as Rumblestrip's
// App may not change the CI: on any page of its files, by a renamed
// file's old path too, or anywhere in a list GitHub doesn't give whole.
func TestAChangeToTheWorkflowsChangesTheCI(t *testing.T) {
	page := func(n int, prefix string) []string {
		names := make([]string, 0, n)
		for i := range n {
			names = append(names, fmt.Sprintf("%s%d.go", prefix, i))
		}
		return names
	}
	for name, c := range map[string]struct {
		pages [][]string
		ci    bool
	}{
		"a Go file":                     {[][]string{{"internal/notes/notes.go"}}, false},
		"a workflow":                    {[][]string{{"go.mod", ".github/workflows/rumblestrip.yml"}}, true},
		"a workflow moved out":          {[][]string{{".github/workflows/ci.yml->ci/ci.yml"}}, true},
		"a workflow on the second page": {[][]string{page(100, "internal/x"), {".github/workflows/rumblestrip.yml"}}, true},
		"3,000 files, GitHub's most":    {slices.Repeat([][]string{page(100, "internal/x")}, 30), true},
	} {
		gh := noOff(newGitHub(t, map[string]string{}))
		for n, names := range c.pages {
			gh.answers[fmt.Sprintf("GET repos/o/r/pulls/7/files?per_page=100&page=%d", n+1)] = files(t, names...)
		}
		if len(c.pages[len(c.pages)-1]) == 100 && len(c.pages) < 30 {
			gh.answers[fmt.Sprintf("GET repos/o/r/pulls/7/files?per_page=100&page=%d", len(c.pages)+1)] = "[]"
		}
		if p, err := ci.Planned(t.Context(), gh, change("octo")); err != nil || p.CI != c.ci {
			t.Errorf("%s: changes the CI %v, %v; want %v", name, p.CI, err, c.ci)
		}
	}
}
