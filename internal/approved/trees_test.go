package approved_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/McReaper/rumblestrip-go/internal/approved"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
)

// WHY: the fake answers each commit's tree by its path, or fails it with
// GitHub's status.
type treesGitHub struct {
	trees  map[string]string
	status map[string]int
}

func (f treesGitHub) Call(_ context.Context, r ghapi.Request) ([]byte, error) {
	sha := strings.TrimSuffix(strings.TrimPrefix(r.Path, "repos/o/r/git/trees/"), "?recursive=1")
	if status, ok := f.status[sha]; ok {
		return nil, fmt.Errorf("gh api: %w", &ghapi.HTTPError{Status: status, Message: fmt.Sprintf("(HTTP %d)", status)})
	}
	return []byte(f.trees[sha]), nil
}

var (
	c1 = strings.Repeat("1", 40)
	c2 = strings.Repeat("2", 40)
)

const tree1 = `{"sha": "t1", "truncated": false, "tree": [
	{"path": "features", "type": "tree", "sha": "d1"},
	{"path": "features/notes.feature", "type": "blob", "sha": "b1"},
	{"path": "go.mod", "type": "blob", "sha": "b2"},
	{"path": "vendor/x", "type": "commit", "sha": "s1"}]}`

func written(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		files[e.Name()] = string(data)
	}
	return files
}

// WHY: each approved commit's files, as review reads them, so a commit a
// rebase left behind still counts. A tree GitHub no longer gives approves
// nothing, and the log says so.
func TestEachApprovedCommitsTreeIsWrittenAndALostOneApprovesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "approved-trees")
	var notice strings.Builder
	gh := treesGitHub{trees: map[string]string{c1: tree1}, status: map[string]int{c2: 404}}
	if err := (approved.Trees{API: gh, Repo: "o/r", Dir: dir, Notice: &notice}).Write(t.Context(), []string{c1, c2}); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(map[string]string{c1: "b1 features/notes.feature\nb2 go.mod\n"}, written(t, dir)); diff != "" {
		t.Errorf("the trees (-want +got):\n%s", diff)
	}
	if want := "::notice::GitHub gives no tree of approved commit " + c2 + ": what it approved holds no longer\n"; notice.String() != want {
		t.Errorf("notice %q, want %q", notice.String(), want)
	}
}

// WHY: only GitHub's 404 says a tree is gone. Any other failure, or a name
// that is no commit's stops the step: it never stands for an approval
// withdrawn.
func TestAFailedTreeStopsTheStep(t *testing.T) {
	for name, gh := range map[string]treesGitHub{
		"GitHub's 503":   {status: map[string]int{c1: 503}},
		"GitHub's 403":   {status: map[string]int{c1: 403}},
		"not JSON":       {trees: map[string]string{c1: "<html>"}},
		"no commit name": {trees: map[string]string{"../x": tree1}},
	} {
		commit := c1
		if name == "no commit name" {
			commit = "../x"
		}
		dir := t.TempDir()
		if err := (approved.Trees{API: gh, Repo: "o/r", Dir: dir, Notice: &strings.Builder{}}).Write(t.Context(), []string{commit}); err == nil {
			t.Errorf("%s: no error; wrote %v", name, written(t, dir))
		}
	}
}

// WHY: GitHub cuts a tree past 100,000 entries. What it gives is written,
// so the files it holds stay approved, and the log says the rest isn't.
func TestATreeGitHubCutsShortIsWrittenAsGivenWithANotice(t *testing.T) {
	dir := t.TempDir()
	var notice strings.Builder
	gh := treesGitHub{trees: map[string]string{c1: strings.Replace(tree1, `"truncated": false`, `"truncated": true`, 1)}}
	if err := (approved.Trees{API: gh, Repo: "o/r", Dir: dir, Notice: &notice}).Write(t.Context(), []string{c1}); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(map[string]string{c1: "b1 features/notes.feature\nb2 go.mod\n"}, written(t, dir)); diff != "" {
		t.Errorf("the trees (-want +got):\n%s", diff)
	}
	if want := "::notice::GitHub gives only part of the tree of approved commit " + c1 + ": a file it leaves out isn't approved\n"; notice.String() != want {
		t.Errorf("notice %q, want %q", notice.String(), want)
	}
}
