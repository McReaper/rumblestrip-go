package git_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/git"
)

func TestOriginRepoReadsEachFormOfAGitHubURL(t *testing.T) {
	for url, want := range map[string]string{
		"https://github.com/octo/notes.git":    "octo/notes",
		"https://github.com/octo/notes":        "octo/notes",
		"git@github.com:octo/notes.git":        "octo/notes",
		"ssh://git@github.com/octo/notes.git/": "octo/notes",
	} {
		dir := t.TempDir()
		for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", url}} {
			cmd := exec.CommandContext(t.Context(), "git", args...)
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
		if got, err := git.OriginRepo(t.Context(), dir); err != nil || got != want {
			t.Errorf("origin %s: %q, %v, want %q", url, got, err, want)
		}
	}
}

func TestOriginRepoRefusesAnotherHost(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "https://gitlab.com/octo/notes.git"}} {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if got, err := git.OriginRepo(t.Context(), dir); err == nil {
		t.Errorf("a GitLab origin: %q, want an error", got)
	}
}

func TestToplevelIsTheRootOfTheWorkingTree(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.CommandContext(t.Context(), "git", "init", "-q")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	sub := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(sub, 0o750); err != nil {
		t.Fatal(err)
	}
	got, err := git.Toplevel(t.Context(), sub)
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath, err := filepath.EvalSymlinks(got); err != nil || !strings.EqualFold(gotPath, want) {
		t.Errorf("Toplevel from %s = %q, want %q", sub, got, want)
	}
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{
		"-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false",
	}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// WHY: a clone sets origin/HEAD, but a repository pushed to a new remote
// has none: origin itself names its default branch then.
func TestDefaultBranchIsOriginsWhetherOrNotOriginHEADIsSet(t *testing.T) {
	origin := t.TempDir()
	gitIn(t, origin, "init", "-q", "-b", "trunk")
	gitIn(t, origin, "commit", "-q", "--allow-empty", "-m", "first")
	if got, err := git.DefaultBranch(t.Context(), origin); err == nil {
		t.Errorf("DefaultBranch, no origin: %q, want an error", got)
	}
	clone := filepath.Join(t.TempDir(), "clone")
	gitIn(t, t.TempDir(), "clone", "-q", origin, clone)
	if got, err := git.DefaultBranch(t.Context(), clone); err != nil || got != "origin/trunk" {
		t.Errorf("DefaultBranch, origin/HEAD set: %q, %v, want origin/trunk", got, err)
	}
	gitIn(t, clone, "remote", "set-head", "origin", "--delete")
	if got, err := git.DefaultBranch(t.Context(), clone); err != nil || got != "origin/trunk" {
		t.Errorf("DefaultBranch, origin/HEAD unset: %q, %v, want origin/trunk", got, err)
	}
}

// WHY: a change goes into origin's default branch unless the command
// names another; a clone that can't tell still tries main.
func TestTheBaseIsOriginsDefaultBranchElseMain(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	if got := git.Base(t.Context(), dir, ""); got != "origin/main" {
		t.Errorf("no origin: Base = %s, want origin/main", got)
	}
	gitIn(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	if got := git.Base(t.Context(), dir, ""); got != "origin/trunk" {
		t.Errorf("origin/HEAD at trunk: Base = %s, want origin/trunk", got)
	}
	if got := git.Base(t.Context(), dir, "base"); got != "base" {
		t.Errorf("base named: Base = %s, want base", got)
	}
}
