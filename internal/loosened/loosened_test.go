package loosened_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/loosened"
	"github.com/McReaper/rumblestrip-go/internal/platform/git"
	"github.com/google/go-cmp/cmp"
)

type repo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T, files map[string]string) repo {
	t.Helper()
	r := repo{t, t.TempDir()}
	r.git("init", "-q")
	r.git("config", "user.email", "test@example.com")
	r.git("config", "user.name", "test")
	r.git("config", "commit.gpgsign", "false")
	r.write(files)
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "base")
	r.git("branch", "base")
	return r
}

func (r repo) git(args ...string) {
	r.t.Helper()
	if _, err := git.Run(r.t.Context(), r.dir, args...); err != nil {
		r.t.Fatal(err)
	}
}

func (r repo) write(files map[string]string) {
	r.t.Helper()
	for name, text := range files {
		file := filepath.Join(r.dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			r.t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			r.t.Fatal(err)
		}
	}
}

// WHY: the change is committed but for what the test leaves in the tree.
func (r repo) commit(files map[string]string, deleted ...string) {
	r.t.Helper()
	r.write(files)
	for _, name := range deleted {
		r.git("rm", "-q", "-r", name)
	}
	r.git("add", "-A")
	r.git("commit", "-q", "--allow-empty", "-m", "change")
}

func (r repo) list() []string {
	r.t.Helper()
	items, err := loosened.List(r.t.Context(), r.dir, "base")
	if err != nil {
		r.t.Fatal(err)
	}
	return items
}

const (
	gates = ".rumblestrip/gates.json"
	ci    = ".github/workflows/ci.yml"
	kept  = "proof/cases/kept/want.txt"
)

// WHY: what judges every app merges once green (ADR 12): the owner reads,
// in plain words, each case and want the change removes or loosens, each
// check it turns off, and a change to ci.yml. A change not yet committed
// counts, as in the guard.
func TestListNamesWhatAChangeLoosens(t *testing.T) {
	r := newRepo(t, map[string]string{
		ci:    "name: ci\n",
		gates: `{"off": {"mutate": "Few tests.", "sweep": "Old code."}}` + "\n",
		kept: "# A comment: vet/loop b.go:2 the loop variable\n!isolated\n!expect-none docs\n!expect-none guard\n" +
			"guard/protected-gates .rumblestrip/gates.json:3 ^the `go-arch-lint` check turns off$\n" +
			"gofmt/format a.go:1 ^the file isn't formatted$\n" +
			"vet/loop b.go:2 the loop variable\nvet/loop b.go:2 the loop variable\n" +
			`docs/due my notes.md:"## Usage" is due` + "\n",
		"proof/cases/gone/want.txt": "gitleaks/key key.txt:1 a key\n",
	})
	r.commit(map[string]string{
		ci:    "name: ci\non: push\n",
		gates: `{"off": {"mutate": "Few tests yet.", "go-arch-lint": "By command."}}` + "\n",
		kept: "!expect-none guard\nguard/protected-gates .rumblestrip/gates.json:4 ^the `go-arch-lint` check turns off$\n" +
			"gofmt/format a.go:1 the file isn't formatted\nvet/loop b.go:2 the loop variable\n" +
			`docs/due my notes.md:"## Usage" ^Usage is due$` + "\n",
	}, "proof/cases/gone")
	r.write(map[string]string{"proof/cases/new/want.txt": "vet/x c.go:1 x\n"})
	want := []string{
		"The workflow that judges every change to Rumblestrip, `.github/workflows/ci.yml`, changes: 1 line added and 0 lines removed.",
		"The `go-arch-lint` check turns off, because `By command.`.",
		"The case `gone` is removed, with every finding it wanted.",
		"The case `kept` no longer wants `!expect-none docs`.",
		"The case `kept` wants less at `gofmt/format a.go:1`: `the file isn't formatted` matches more than `^the file isn't formatted$`.",
		"The case `kept` no longer wants `vet/loop b.go:2 the loop variable`.",
	}
	if diff := cmp.Diff(want, r.list()); diff != "" {
		t.Errorf("listed (-want +got):\n%s", diff)
	}
}

// WHY: a want rewritten in place is loosened only when it matches more than
// it did: an anchor dropped, a word or a rune cut, a wildcard, a wider
// class or a branch where a text was. A message that changes, says more,
// or narrows wants no less.
func TestAWantIsLoosenedOnlyWhenItMatchesMore(t *testing.T) {
	looser := []struct{ before, after string }{
		{`^the file isn't formatted$`, `^the file isn't formatted`},
		{`the check turns off, because why`, `the check turns off`},
		{`was last reread on 2026-11-15`, `was last reread on \d{4}-\d\d-\d\d`},
		{`call to slug\.Make`, `call to slug.Make`},
		{`a b`, `a.*b`},
		{`a b`, `a\sb`},
		{`foo`, `foo|bar`},
		{`foo`, `bar|foo`},
		{`foo`, `(foo|bar)`},
		{`^foo$`, `^(foo|bar)$`},
		{`[a]x`, `[a-z]x`},
		{`\d+ lines`, `\w+ lines`},
		{`foo.`, `foo`},
		{`ab`, `a?b`},
	}
	narrower := []struct{ before, after string }{
		{`T2: the check`, `use of a "T2: the check`},
		{`the limit is 400`, `^T3: the limit is 400: split it$`},
		{`the old message`, `the new message`},
		{`a|b`, `b|a`},
		{`foo|bar`, `foo`},
		{`[a-z]x`, `[a]x`},
		{`\w+ lines`, `\d+ lines`},
	}
	// WHY: each want sits in a file of its own, so none reads as another
	// moved there.
	var before, after string
	var want []string
	for i, w := range append(looser, narrower...) {
		at := "vet/x a" + strconv.Itoa(i) + ".go:1"
		before += at + " " + w.before + "\n"
		after += at + " " + w.after + "\n"
		if i < len(looser) {
			want = append(want, "The case `kept` wants less at `"+at+"`: `"+w.after+"` matches more than `"+w.before+"`.")
		}
	}
	r := newRepo(t, map[string]string{kept: before})
	r.commit(map[string]string{kept: after})
	if diff := cmp.Diff(want, r.list()); diff != "" {
		t.Errorf("listed (-want +got):\n%s", diff)
	}
}

// WHY: a case added, a want moved to another line, a check turned back on
// or kept off for a new reason, and any other file judge no less.
func TestListNamesNothingForAChangeThatLoosensNothing(t *testing.T) {
	r := newRepo(t, map[string]string{
		gates:       `{"off": {"mutate": "Few tests.", "sweep": "Old code."}}` + "\n",
		kept:        "vet/x a.go:1 x\n",
		"README.md": "An app.\n",
	})
	r.commit(map[string]string{
		gates:                      `{"off": {"mutate": "Few tests yet."}}` + "\n",
		kept:                       "# Moved.\nvet/x a.go:2 x\nvet/y a.go:3 y\n",
		"proof/cases/new/want.txt": "vet/x c.go:1 x\n",
		"README.md":                "An app, said again.\n",
	})
	if got := r.list(); len(got) != 0 {
		t.Errorf("listed %q, want nothing", got)
	}
}

// WHY: the workflow deleted or moved, the gates' file deleted, or one that
// can't be read, each still tells the owner what changed.
func TestListNamesTheWorkflowAndTheGatesHoweverTheyChange(t *testing.T) {
	r := newRepo(t, map[string]string{ci: "name: ci\non: push\n", gates: `{"off": {"mutate": "Few tests."}}` + "\n"})
	r.commit(map[string]string{gates: `{"off": {"sweep": }}` + "\n"}, ci)
	want := []string{
		"The workflow that judges every change to Rumblestrip, `.github/workflows/ci.yml`, is deleted.",
		"`.rumblestrip/gates.json` changes, and which checks it turns off can't be read: " +
			"`.rumblestrip/gates.json isn't JSON: invalid character '}' looking for beginning of value`.",
	}
	if diff := cmp.Diff(want, r.list()); diff != "" {
		t.Errorf("listed (-want +got):\n%s", diff)
	}
	moved := newRepo(t, map[string]string{ci: "name: ci\non: push\n"})
	moved.git("mv", ci, ".github/workflows/judge.yml")
	want = []string{"The workflow that judges every change to Rumblestrip, `.github/workflows/ci.yml`, moves to `.github/workflows/judge.yml`."}
	if diff := cmp.Diff(want, moved.list()); diff != "" {
		t.Errorf("moved: listed (-want +got):\n%s", diff)
	}
}

// WHY: CI runs the change's own lister, so a change that guts it, or the
// proof's reader of the wants, would list nothing: the owner reads that it
// changed, as with ci.yml.
func TestListNamesAChangeToTheListerItself(t *testing.T) {
	r := newRepo(t, map[string]string{
		"internal/loosened/wants.go":  "package loosened\n",
		"cmd/rumblestrip/loosened.go": "package main\n",
		"proof/harness_test.go":       "package proof_test\n",
	})
	r.commit(map[string]string{
		"internal/loosened/wants.go": "package loosened\n\nfunc looser() bool { return false }\n",
		"proof/harness_test.go":      "package proof_test\n\n// The wants.\n",
	}, "cmd/rumblestrip/loosened.go")
	want := []string{
		"The code that lists what a change loosens, `cmd/rumblestrip/loosened.go`, is deleted.",
		"The code that lists what a change loosens, `internal/loosened/wants.go`, changes: 2 lines added and 0 lines removed.",
		"The proof's reader of the cases' wants, `proof/harness_test.go`, changes: 2 lines added and 0 lines removed.",
	}
	if diff := cmp.Diff(want, r.list()); diff != "" {
		t.Errorf("listed (-want +got):\n%s", diff)
	}
}

// WHY: a case renamed is the same case: it isn't removed, and a want it
// loosens on the way is listed under its new name.
func TestARenamedCaseIsComparedWithWhatItWas(t *testing.T) {
	wants := "!isolated\nvet/a a.go:1 ^the first finding$\nvet/b b.go:2 the second finding\nvet/c c.go:3 the third finding\n"
	r := newRepo(t, map[string]string{"proof/cases/old/want.txt": wants})
	r.git("mv", "proof/cases/old", "proof/cases/new")
	r.commit(map[string]string{"proof/cases/new/want.txt": strings.Replace(wants, "^the first finding$", "the first finding", 1)})
	want := []string{"The case `new` wants less at `vet/a a.go:1`: `the first finding` matches more than `^the first finding$`."}
	if diff := cmp.Diff(want, r.list()); diff != "" {
		t.Errorf("listed (-want +got):\n%s", diff)
	}
}
