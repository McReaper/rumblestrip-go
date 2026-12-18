package proof_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// WHY: the workflow writes, for each commit a code owner approved, its tree
// as `<blob> <path>` lines from GitHub's API; this writes the same from git.
func approveHead(t *testing.T, dir, trees string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", "ls-tree", "-r", "--format=%(objectname) %(path)", "HEAD")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-tree: %v", err)
	}
	if err := os.MkdirAll(trees, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(trees, "approved"), out, 0o600); err != nil {
		t.Fatal(err)
	}
}

func commitFile(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "after the approval")
}

// WHY: approving the last commit only made the owner approve the same
// protected change after each push, and pushed the agent to stop asking.
// The approval holds the protected files' content, the spec's included:
// the code goes on without asking again, a spec's pull request is pushed
// again without asking (it holds nothing but the spec), and touching one
// reopens it.
func TestTheMergeCheckKeepsAnApprovalWhileTheProtectedFilesStayAsApproved(t *testing.T) {
	for name, c := range map[string]struct {
		after   map[string]string
		touched string
	}{
		"guard-protected": {map[string]string{"README.md": "notes, with more said about them\n"}, "AGENTS.md"},
		"guard-spec":      {nil, "features/notes.feature"},
	} {
		dir := changeOf(t, caseNamed(t, name))
		trees := t.TempDir()
		approveHead(t, dir, trees)
		commitFile(t, dir, c.after)
		if out, code := guardRun(t, dir, "--ci", "--approved-trees", trees); code != 0 {
			t.Errorf("%s: pushed again, the protected files as approved: exit %d, want 0\n%s", name, code, out)
		}
		commitFile(t, dir, map[string]string{c.touched: "Feature: Notes\n"})
		if out, code := guardRun(t, dir, "--ci", "--approved-trees", trees); code != 1 {
			t.Errorf("%s: %s touched after the approval: exit %d, want 1\n%s", name, c.touched, code, out)
		}
	}
}
