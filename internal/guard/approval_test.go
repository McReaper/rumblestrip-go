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

func (r repo) covered(fs []guard.Finding, a guard.Approval) []string {
	r.t.Helper()
	a.Dir = r.dir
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
	approved := guard.Approval{Trees: []guard.Tree{r.tree()}}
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
	approved := guard.Approval{Trees: []guard.Tree{r.tree()}}
	if diff := cmp.Diff([]string{"protected-spec"}, r.covered(changedTest, approved)); diff != "" {
		t.Errorf("deleted as approved (-want +got):\n%s", diff)
	}
	r.commit(map[string]string{"x_test.go": "package x // back again\n"})
	if got := r.covered(changedTest, approved); len(got) != 0 {
		t.Errorf("brought back after an approved deletion: covered %v, want none", got)
	}
}

// WHY: a power is one finding a package, at its weightiest call, and the
// call's file need not change for the package to gain another (#166).
func TestAPowerApprovedForAPackageIsAskedAgainWhenItGainsAnother(t *testing.T) {
	r := newRepo(t)
	r.commit(map[string]string{"go.mod": "module x\n", "infra/http.go": "package infra // calls net/http\n"})
	approved := guard.Approval{Trees: []guard.Tree{r.tree()}}
	network := []guard.Finding{{
		Rule: "protected-capability", File: "infra/http.go", Line: 1,
		Message: "T2: infra can now reach the network: a new power over the world outside the program, so the owner approves it before merge",
	}}
	r.commit(map[string]string{"infra/http_test.go": "package infra // a test\n", "README.md": "notes\n"})
	if diff := cmp.Diff([]string{"protected-capability"}, r.covered(network, approved)); diff != "" {
		t.Errorf("only a test and a doc moved (-want +got):\n%s", diff)
	}
	r.commit(map[string]string{"infra/run.go": "package infra // calls os/exec\n"})
	both := []guard.Finding{{
		Rule: "protected-capability", File: "infra/http.go", Line: 1,
		Message: "T2: infra can now reach the network and run other programs: a new power over the world outside the program, so the owner approves it before merge",
	}}
	if got := r.covered(both, approved); len(got) != 0 {
		t.Errorf("approved to reach the network, then running other programs: covered %v, want none", got)
	}
}

// WHY: capslock follows the values a package is handed and the libraries
// it calls into, so another package's code or a library's update can give
// a package a power while its own files stay as approved.
func TestAPowerStaysApprovedOnlyWhileTheCodeAndTheLibrariesDo(t *testing.T) {
	for name, moved := range map[string]map[string]string{
		"another package's code":    {"main.go": "package main // hands infra a net.Conn\n"},
		"the libraries it pins":     {"go.sum": "example.com/lib v1.1.0 h1:new=\n"},
		"the modules it depends on": {"go.mod": "module x\n\nrequire example.com/lib v1.1.0\n"},
	} {
		r := newRepo(t)
		r.commit(map[string]string{"go.mod": "module x\n", "go.sum": "", "infra/http.go": "package infra // calls lib.Get\n"})
		approved := guard.Approval{Trees: []guard.Tree{r.tree()}}
		network := []guard.Finding{{Rule: "protected-capability", File: "infra/http.go", Line: 1}}
		if diff := cmp.Diff([]string{"protected-capability"}, r.covered(network, approved)); diff != "" {
			t.Errorf("%s: nothing moved (-want +got):\n%s", name, diff)
		}
		r.commit(moved)
		if got := r.covered(network, approved); len(got) != 0 {
			t.Errorf("%s moved after the approval: covered %v, want none", name, got)
		}
	}
}

// WHY: a library's finding is about its package, a directory: it holds
// while the package's own files do.
func TestALibrarysBreakStaysApprovedWhileItsPackageDoes(t *testing.T) {
	r := newRepo(t)
	r.commit(map[string]string{"pkg/slug/slug.go": "package slug // Make is gone\n", "pkg/slug/sub/sub.go": "package sub\n"})
	approved := guard.Approval{Trees: []guard.Tree{r.tree()}}
	removed := []guard.Finding{{
		Rule: "protected-api", File: "pkg/slug",
		Message: "E5: an incompatible change to the library's API, Make: removed: every program that imports it breaks; the owner approves it",
	}}
	r.commit(map[string]string{"pkg/slug/slug_test.go": "package slug // a test\n", "pkg/slug/sub/sub.go": "package sub // another package\n"})
	if diff := cmp.Diff([]string{"protected-api"}, r.covered(removed, approved)); diff != "" {
		t.Errorf("only a test and another package moved (-want +got):\n%s", diff)
	}
	r.commit(map[string]string{"pkg/slug/more.go": "package slug // another break\n"})
	if got := r.covered(removed, approved); len(got) != 0 {
		t.Errorf("a file added to the package after the approval: covered %v, want none", got)
	}
}

func TestOnlyAnApprovedHeadCoversASizeAndBrokenRulesNever(t *testing.T) {
	r := newRepo(t)
	r.commit(map[string]string{"x.go": "package x\n"})
	fs := []guard.Finding{{Rule: "size-lines"}, {Rule: "bypass-skip", File: "x.go"}}
	if got := r.covered(fs, guard.Approval{Trees: []guard.Tree{r.tree()}}); len(got) != 0 {
		t.Errorf("an approved tree covered %v, want none", got)
	}
	if diff := cmp.Diff([]string{"size-lines"}, r.covered(fs, guard.Approval{Head: true})); diff != "" {
		t.Errorf("an approved head (-want +got):\n%s", diff)
	}
}

func TestReadTreesReadsOneTreePerFileAndNoneWithoutADirectory(t *testing.T) {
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
	want := []guard.Tree{{"x_test.go": "aaa", "dir with space/y.go": "bbb"}, {"x_test.go": "ccc"}}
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
