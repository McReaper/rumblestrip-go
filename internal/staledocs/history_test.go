package staledocs_test

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/staledocs"
)

const code = "package app\n\nfunc A() {}\n\nfunc B() {}\n"

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{
		"-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false",
	}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// WHY: an app's docs are first reread on this day, and a test that rereads
// one again the same day names it.
const firstReread = "2026-11-15"

func app(t *testing.T, docs ...string) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	write(t, filepath.Join(dir, "app.go"), code)
	for _, d := range docs {
		write(t, filepath.Join(dir, d), "# doc\n")
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "app")
	reread(t, dir, rereading{firstReread, docs})
	return dir
}

type rereading struct {
	date string
	docs []string
}

func reread(t *testing.T, dir string, r rereading) {
	t.Helper()
	at := staledocs.Reread{Date: r.date, Commit: gitIn(t, dir, "rev-parse", "HEAD")}
	if err := staledocs.Mark(dir, r.docs, at); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "reread")
}

func docNamed(t *testing.T, r staledocs.Report, p string) staledocs.Doc {
	t.Helper()
	for _, d := range r.Docs {
		if d.Path == p {
			return d
		}
	}
	t.Fatalf("no doc %s in %+v", p, r.Docs)
	return staledocs.Doc{}
}

// WHY: a young app can change a quarter of its code in a day, so a doc
// reread in the morning is due again by the evening.
func TestASecondRereadOnTheSameDayCounts(t *testing.T) {
	dir := app(t, "README.md")
	gitIn(t, dir, "checkout", "-q", "-b", "change")
	write(t, filepath.Join(dir, "app.go"), "package app\n\nfunc C() {}\n")
	r, err := staledocs.Status(t.Context(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if got := paths(r.Required()); got != "README.md" {
		t.Fatalf("Required, the code rewritten since README.md's reread: %q, want README.md", got)
	}
	base, err := staledocs.Base(t.Context(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if err := staledocs.Mark(dir, []string{"README.md"}, staledocs.Reread{Date: firstReread, Commit: base}); err != nil {
		t.Fatal(err)
	}
	if r, err = staledocs.Status(t.Context(), dir, "main"); err != nil {
		t.Fatal(err)
	}
	if got := paths(r.Required()); got != "" {
		t.Errorf("Required, README.md reread again the same day: %q, want none", got)
	}
}

// WHY: rules.md says a doc is due once a quarter of the code has changed
// since its reread: 25% owes the reread and 24% doesn't, so a share
// loosened fails here (#315). Lines added count against the code as it is.
func TestADocIsDueOnceAQuarterOfTheCodeChanged(t *testing.T) {
	lines := func(from, to int) string {
		var b strings.Builder
		for i := from; i < to; i++ {
			fmt.Fprintf(&b, "var v%d = %d\n", i, i)
		}
		return b.String()
	}
	for added, due := range map[int]string{33: "", 34: "README.md"} {
		dir := app(t, "README.md")
		write(t, filepath.Join(dir, "app.go"), "package app\n"+lines(1, 100))
		gitIn(t, dir, "commit", "-q", "-am", "a hundred lines")
		reread(t, dir, rereading{firstReread, []string{"README.md"}})
		gitIn(t, dir, "checkout", "-q", "-b", "change")
		write(t, filepath.Join(dir, "app.go"), "package app\n"+lines(1, 100+added))
		r, err := staledocs.Status(t.Context(), dir, "main")
		if err != nil {
			t.Fatal(err)
		}
		if got := paths(r.Required()); got != due {
			t.Errorf("%d lines added to a hundred: owed %q, want %q", added, got, due)
		}
	}
}

// WHY: a pull request is squashed, so the commit that brings its reread to
// the base brings the code it was reread against too.
func TestARereadCountsItsOwnPullRequestsCodeAsRead(t *testing.T) {
	dir := app(t, "README.md")
	gitIn(t, dir, "checkout", "-q", "-b", "first")
	write(t, filepath.Join(dir, "app.go"), code+"\nfunc C() {}\n\nfunc D() {}\n")
	reread(t, dir, rereading{"2026-11-16", []string{"README.md"}})
	gitIn(t, dir, "checkout", "-q", "main")
	gitIn(t, dir, "merge", "-q", "--squash", "first")
	gitIn(t, dir, "commit", "-q", "-m", "first")
	gitIn(t, dir, "checkout", "-q", "-b", "second")
	write(t, filepath.Join(dir, "app.go"), code+"\nfunc C() {}\n\nfunc D() {}\nfunc E() {}\n")
	r, err := staledocs.Status(t.Context(), dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if d := docNamed(t, r, "README.md"); d.Due {
		t.Errorf("README.md, after the pull request that reread it, one line of code: due, %s; want not due", d.Since())
	}
}

// WHY: README.md names a commit from before the code was rewritten,
// docs/guide.md one from after, and docs/notes.md a file's content.
func rewritten(t *testing.T) string {
	t.Helper()
	dir := app(t, "README.md", "docs/guide.md")
	content := filepath.Join(t.TempDir(), "app.go")
	write(t, content, "package app\n\nfunc C() {}\n")
	write(t, filepath.Join(dir, "docs", "notes.md"), "# notes\n")
	if err := staledocs.Mark(dir, []string{"docs/notes.md"}, staledocs.Reread{Date: firstReread, Commit: gitIn(t, dir, "hash-object", content)}); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "notes")
	write(t, filepath.Join(dir, "app.go"), "package app\n\nfunc C() {}\n")
	gitIn(t, dir, "commit", "-q", "-am", "rewrite")
	reread(t, dir, rereading{"2026-11-16", []string{"docs/guide.md"}})
	return dir
}

// WHY: a shallow clone holds its last few commits only: git blame there
// would take an older reread for one made at the oldest commit it holds.
func TestAShallowCloneCountsFromTheCommitALineNames(t *testing.T) {
	clone := filepath.Join(t.TempDir(), "clone")
	gitIn(t, t.TempDir(), "clone", "-q", "--depth", "2", "file://"+filepath.ToSlash(rewritten(t)), clone)
	r, err := staledocs.Status(t.Context(), clone, "origin/main")
	if err != nil {
		t.Fatal(err)
	}
	if d := docNamed(t, r, "README.md"); !d.Due || !strings.HasPrefix(d.Since(), "was last reread on 2026-11-15, against commit ") || !strings.HasSuffix(d.Since(), ", which this clone lacks") {
		t.Errorf("README.md, reread against a commit the clone lacks: due %v, %s; want due, the commit lacking", d.Due, d.Since())
	}
	if d := docNamed(t, r, "docs/notes.md"); !d.Due || !strings.HasSuffix(d.Since(), ", which is no commit") {
		t.Errorf("docs/notes.md, its line naming a file's content: due %v, %s; want due, no commit", d.Due, d.Since())
	}
	if d := docNamed(t, r, "docs/guide.md"); d.Due || d.Unknown != "" || d.Date != "2026-11-16" {
		t.Errorf("docs/guide.md, reread since the code last changed: due %v, %s; want not due", d.Due, d.Since())
	}
}

// WHY: before the first push, origin has no default branch for the change
// to leave: the line then names no commit, and git blame dates it.
func TestARereadIsAgainstWhereTheChangeLeavesOriginsDefaultBranch(t *testing.T) {
	origin := app(t, "README.md")
	if got, err := staledocs.Against(t.Context(), origin, ""); err != nil || got != "" {
		t.Errorf("Against, no origin: %q, %v; want none", got, err)
	}
	clone := filepath.Join(t.TempDir(), "clone")
	gitIn(t, t.TempDir(), "clone", "-q", origin, clone)
	gitIn(t, clone, "commit", "-q", "--allow-empty", "-m", "change")
	want := gitIn(t, origin, "rev-parse", "HEAD")
	if got, err := staledocs.Against(t.Context(), clone, ""); err != nil || got != want {
		t.Errorf("Against, a change on origin's default branch: %q, %v; want %s", got, err, want)
	}
	if got, err := staledocs.Against(t.Context(), clone, "nope"); err == nil {
		t.Errorf("Against, a base that doesn't exist: %q, want an error", got)
	}
}
