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
	"github.com/McReaper/rumblestrip-go/internal/platform/git"
)

// WHY: the fake answers each commit's comparison with main by its path, or
// fails it with GitHub's status.
type compareGitHub struct {
	diffs  map[string]string
	status map[string]int
}

func (f compareGitHub) Call(_ context.Context, r ghapi.Request) ([]byte, error) {
	sha := strings.TrimPrefix(r.Path, "repos/o/r/compare/main...")
	if status, ok := f.status[sha]; ok {
		return nil, fmt.Errorf("gh api: %w", &ghapi.HTTPError{Status: status, Message: fmt.Sprintf("(HTTP %d)", status)})
	}
	return []byte(f.diffs[sha]), nil
}

var (
	c1 = strings.Repeat("1", 40)
	c2 = strings.Repeat("2", 40)
)

// WHY: GitHub gives no diff of a binary file.
const diff1 = `{"files": [
	{"filename": "features/notes.feature", "status": "modified", "patch": "@@ -1,2 +1,2 @@\n Feature: Notes\n-  Old line\n+  New line"},
	{"filename": "logo.png", "status": "added"}]}`

var feature = git.ChangeID([]string{"  Old line"}, []git.Line{{Text: "  New line"}}) + " features/notes.feature\n"

func (f compareGitHub) write(notice *strings.Builder, dir string, commits ...string) error {
	return approved.Edits{API: f, Repo: "o/r", Base: "main", Dir: dir, Notice: notice}.Write(context.Background(), commits)
}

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

// WHY: what each approved commit does to each file, as review reads it, so
// a commit a rebase left behind still counts. A file GitHub shows no diff
// of stays the owner's. A commit GitHub no longer gives approves nothing,
// and the log says so.
func TestEachApprovedCommitsEditsAreWrittenAndALostOneApprovesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "approved-edits")
	var notice strings.Builder
	gh := compareGitHub{diffs: map[string]string{c1: diff1}, status: map[string]int{c2: 404}}
	if err := gh.write(&notice, dir, c1, c2); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(map[string]string{c1: feature}, written(t, dir)); diff != "" {
		t.Errorf("the edits (-want +got):\n%s", diff)
	}
	if want := "::notice::GitHub gives no diff of approved commit " + c2 + ": what it approved holds no longer\n"; notice.String() != want {
		t.Errorf("notice %q, want %q", notice.String(), want)
	}
}

// WHY: only GitHub's 404 says a commit is gone. Any other failure, or a
// name that is no commit's, stops the step: it never stands for an
// approval withdrawn.
func TestAFailedDiffStopsTheStep(t *testing.T) {
	for name, gh := range map[string]compareGitHub{
		"GitHub's 503":   {status: map[string]int{c1: 503}},
		"GitHub's 403":   {status: map[string]int{c1: 403}},
		"not JSON":       {diffs: map[string]string{c1: "<html>"}},
		"no commit name": {diffs: map[string]string{"../x": diff1}},
	} {
		commit := c1
		if name == "no commit name" {
			commit = "../x"
		}
		dir := t.TempDir()
		if err := gh.write(&strings.Builder{}, dir, commit); err == nil {
			t.Errorf("%s: no error; wrote %v", name, written(t, dir))
		}
	}
}

// WHY: GitHub lists at most 300 files of a comparison. What it gives is
// written, so the files it lists stay approved, and the log says the rest
// isn't.
func TestALongListOfFilesIsWrittenAsGivenWithANotice(t *testing.T) {
	dir := t.TempDir()
	var notice strings.Builder
	long := strings.Replace(diff1, `{"filename": "logo.png", "status": "added"}`, strings.Repeat(`{"filename": "logo.png", "status": "added"}, `, 299)+`{"filename": "logo.png", "status": "added"}`, 1)
	if err := (compareGitHub{diffs: map[string]string{c1: long}}).write(&notice, dir, c1); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(map[string]string{c1: feature}, written(t, dir)); diff != "" {
		t.Errorf("the edits (-want +got):\n%s", diff)
	}
	if want := "::notice::GitHub lists only part of what approved commit " + c1 + " changes: a file it leaves out isn't approved\n"; notice.String() != want {
		t.Errorf("notice %q, want %q", notice.String(), want)
	}
}
