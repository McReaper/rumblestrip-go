package guard_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/platform/git"
	"github.com/google/go-cmp/cmp"
)

type repo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T) repo {
	t.Helper()
	r := repo{t, t.TempDir()}
	r.git("init", "-q")
	r.git("config", "user.email", "test@example.com")
	r.git("config", "user.name", "test")
	r.git("config", "commit.gpgsign", "false")
	return r
}

func (r repo) git(args ...string) string {
	r.t.Helper()
	out, err := git.Run(r.t.Context(), r.dir, args...)
	if err != nil {
		r.t.Fatal(err)
	}
	return strings.TrimSpace(out)
}

func (r repo) commit(files map[string]string, deleted ...string) {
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
	for _, name := range deleted {
		r.git("rm", "-q", name)
	}
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "change")
}

// WHY: the workflow writes each approved commit's tree as `<blob> <path>`
// lines, from GitHub's API; this builds the same from git.
func (r repo) tree() guard.Tree {
	r.t.Helper()
	t, err := guard.ParseTree(r.git("ls-tree", "-r", "--format=%(objectname) %(path)", "HEAD"))
	if err != nil {
		r.t.Fatal(err)
	}
	return t
}

// WHY: the workflow names each approved commit's tree by the commit's id.
func (r repo) approved() map[string]guard.Tree {
	r.t.Helper()
	return map[string]guard.Tree{r.git("rev-parse", "HEAD"): r.tree()}
}

func (r repo) covered(fs []guard.Finding, a guard.Approval) []string {
	r.t.Helper()
	if a.Dir == "" {
		a.Dir = r.dir
	}
	got, err := guard.Covered(r.t.Context(), fs, a)
	if err != nil {
		r.t.Fatal(err)
	}
	return rules(got)
}

var changedTest = []guard.Finding{{Rule: "protected-spec", File: "x_test.go"}}

func TestAnApprovedFileStaysApprovedUntilItsContentChanges(t *testing.T) {
	r := newRepo(t)
	r.commit(map[string]string{"x_test.go": "package x // v1\n"})
	r.commit(map[string]string{"x_test.go": "package x // v2, the change the owner approves\n"})
	approved := guard.Approval{Trees: r.approved()}
	r.commit(map[string]string{"x.go": "package x // the code goes on\n"})
	if diff := cmp.Diff([]string{"protected-spec"}, r.covered(changedTest, approved)); diff != "" {
		t.Errorf("the test as approved, the code moved on (-want +got):\n%s", diff)
	}
	r.commit(map[string]string{"x_test.go": "package x // v3, touched after the approval\n"})
	if got := r.covered(changedTest, approved); len(got) != 0 {
		t.Errorf("the test touched after the approval: covered %v, want none", got)
	}
}

func TestAnApprovedDeletionStaysApprovedWhileTheFileStaysDeleted(t *testing.T) {
	r := newRepo(t)
	r.commit(map[string]string{"x_test.go": "package x\n", "x.go": "package x\n"})
	r.commit(nil, "x_test.go")
	approved := guard.Approval{Trees: r.approved()}
	if diff := cmp.Diff([]string{"protected-spec"}, r.covered(changedTest, approved)); diff != "" {
		t.Errorf("deleted as approved (-want +got):\n%s", diff)
	}
	r.commit(map[string]string{"x_test.go": "package x // back again\n"})
	if got := r.covered(changedTest, approved); len(got) != 0 {
		t.Errorf("brought back after an approved deletion: covered %v, want none", got)
	}
}

// WHY: the approved trees start at the repository's root, and a finding's
// path at its module's.
func TestAModuleInASubdirectoryIsComparedFromTheRepositorysRoot(t *testing.T) {
	r := newRepo(t)
	r.commit(map[string]string{"app/go.mod": "module x\n", "app/x_test.go": "package x // v1\n"})
	approved := guard.Approval{Dir: filepath.Join(r.dir, "app"), Trees: r.approved()}
	r.commit(map[string]string{"README.md": "notes\n"})
	if diff := cmp.Diff([]string{"protected-spec"}, r.covered(changedTest, approved)); diff != "" {
		t.Errorf("the module's test as approved (-want +got):\n%s", diff)
	}
	r.commit(map[string]string{"app/x_test.go": "package x // v2, touched after the approval\n"})
	if got := r.covered(changedTest, approved); len(got) != 0 {
		t.Errorf("the module's test touched after the approval: covered %v, want none", got)
	}
}

// WHY: the owner reads the spec, not the code (ADR 9): their approval of a
// change over the size read nothing, so it covers the size no more than a
// broken rule.
func TestNoApprovalCoversTheSizeOrABrokenRule(t *testing.T) {
	r := newRepo(t)
	r.commit(map[string]string{"x.go": "package x\n"})
	fs := []guard.Finding{{Rule: "size-lines"}, {Rule: "size-modules"}, {Rule: "bypass-skip", File: "x.go"}}
	if got := r.covered(fs, guard.Approval{Trees: r.approved()}); len(got) != 0 {
		t.Errorf("an approved tree covered %v, want none", got)
	}
	if got := r.covered(fs, guard.Approval{Head: true}); len(got) != 0 {
		t.Errorf("an approved head covered %v, want none", got)
	}
}

// WHY: the sheet words a tool's change the same way whatever its new
// schema, so only the commit the owner approved shows the tool they read:
// an approved tree, even HEAD's, leaves it to an approval of HEAD.
func TestOnlyAnApprovalOfHeadCoversAToolsChange(t *testing.T) {
	r := newRepo(t)
	r.commit(map[string]string{"cmd/notes/main.go": "package main\n"})
	fs := []guard.Finding{{Rule: "protected-tools", File: "cmd/notes", Criterion: "E5", Subject: "a new tool, find_notes", Fix: "the owner approves it"}}
	if got := r.covered(fs, guard.Approval{Trees: r.approved()}); len(got) != 0 {
		t.Errorf("an approved tree covered %v, want none", got)
	}
	if diff := cmp.Diff([]string{"protected-tools"}, r.covered(fs, guard.Approval{Head: true})); diff != "" {
		t.Errorf("an approved head (-want +got):\n%s", diff)
	}
}

func TestReadTreesReadsEachCommitsTreeAndNoneWithoutADirectory(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{"c1": "aaa x_test.go\nbbb dir with space/y.go\n", "c2": "ccc x_test.go\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := guard.ReadTrees(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]guard.Tree{"c1": {"x_test.go": "aaa", "dir with space/y.go": "bbb"}, "c2": {"x_test.go": "ccc"}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ReadTrees (-want +got):\n%s", diff)
	}
	for _, missing := range []string{"", filepath.Join(dir, "nowhere")} {
		if got, err := guard.ReadTrees(missing); err != nil || len(got) != 0 {
			t.Errorf("ReadTrees(%q) = %v, %v; want none", missing, got, err)
		}
	}
	if _, err := guard.ParseTree("aaa\n"); err == nil {
		t.Error("ParseTree accepted a line without a path")
	}
}
