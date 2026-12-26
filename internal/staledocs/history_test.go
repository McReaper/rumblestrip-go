package staledocs_test

import (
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

func app(t *testing.T, date string, docs ...string) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	write(t, filepath.Join(dir, "app.go"), code)
	for _, d := range docs {
		write(t, filepath.Join(dir, d), "# doc\n")
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "app")
	reread(t, dir, rereading{date, docs})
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
	dir := app(t, "2026-11-15", "README.md")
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
	if err := staledocs.Mark(dir, []string{"README.md"}, staledocs.Reread{Date: "2026-11-15", Commit: base}); err != nil {
		t.Fatal(err)
	}
	if r, err = staledocs.Status(t.Context(), dir, "main"); err != nil {
		t.Fatal(err)
	}
	if got := paths(r.Required()); got != "" {
		t.Errorf("Required, README.md reread again the same day: %q, want none", got)
	}
}

// WHY: README.md names a commit from before the code was rewritten, and
// docs/guide.md one from after.
func rewritten(t *testing.T) string {
	t.Helper()
	dir := app(t, "2026-11-15", "README.md", "docs/guide.md")
	write(t, filepath.Join(dir, "app.go"), "package app\n\nfunc C() {}\n")
	gitIn(t, dir, "commit", "-q", "-am", "rewrite")
	reread(t, dir, rereading{"2026-11-16", []string{"docs/guide.md"}})
	return dir
}

func TestTheShareOfCodeChangedIsCountedFromTheCommitALineNames(t *testing.T) {
	r, err := staledocs.Status(t.Context(), rewritten(t), "main")
	if err != nil {
		t.Fatal(err)
	}
	if d := docNamed(t, r, "README.md"); !d.Due || d.Missing || d.Changed < staledocs.Share {
		t.Errorf("README.md, the code rewritten since its reread: due %v, %s; want due", d.Due, d.Since())
	}
	if d := docNamed(t, r, "docs/guide.md"); d.Due || d.Changed != 0 {
		t.Errorf("docs/guide.md, reread since the code last changed: due %v, %s; want not due", d.Due, d.Since())
	}
}

// WHY: a shallow clone holds its last few commits only: git blame there
// would take an older reread for one made at the oldest commit it holds.
func TestAShallowCloneReadsTheRereadsFromTheirLines(t *testing.T) {
	clone := filepath.Join(t.TempDir(), "clone")
	gitIn(t, t.TempDir(), "clone", "-q", "--depth", "2", "file://"+filepath.ToSlash(rewritten(t)), clone)
	r, err := staledocs.Status(t.Context(), clone, "origin/main")
	if err != nil {
		t.Fatal(err)
	}
	if d := docNamed(t, r, "README.md"); !d.Due || !d.Missing || !strings.HasPrefix(d.Since(), "was last reread on 2026-11-15, against commit ") {
		t.Errorf("README.md, reread against a commit the clone lacks: due %v, %s; want due, the commit missing", d.Due, d.Since())
	}
	if d := docNamed(t, r, "docs/guide.md"); d.Due || d.Missing || d.Date != "2026-11-16" {
		t.Errorf("docs/guide.md, reread since the code last changed: due %v, %s; want not due", d.Due, d.Since())
	}
}
