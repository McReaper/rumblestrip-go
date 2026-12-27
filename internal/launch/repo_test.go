package launch_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/launch"
)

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

// WHY: the launcher reads the pin from the repository's rumblestrip.yml, as
// rumblestrip init writes it.
func pinned(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	workflows := filepath.Join(dir, ".github", "workflows")
	if err := os.MkdirAll(filepath.Join(dir, "internal"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(workflows, 0o700); err != nil {
		t.Fatal(err)
	}
	line := "    uses: McReaper/rumblestrip-go/.github/workflows/rumblestrip-check.yml@" + pin + " # v0.8.0\n"
	if err := os.WriteFile(filepath.Join(workflows, "rumblestrip.yml"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "pin")
	return dir
}

// WHY: git on the host names origin's default branch, from origin/HEAD;
// with no origin, it names none.
func TestTheLauncherReadsOriginsDefaultBranchOnTheHost(t *testing.T) {
	dir := pinned(t)
	if r, err := launch.Load(t.Context(), dir); err != nil || r.DefaultBranch != "" {
		t.Errorf("no origin: Load = %+v, %v, want no default branch", r, err)
	}
	gitIn(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	if r, err := launch.Load(t.Context(), dir); err != nil || r.DefaultBranch != "origin/trunk" {
		t.Errorf("origin/HEAD at trunk: Load = %+v, %v, want origin/trunk", r, err)
	}
}

// WHY: the launcher reads the pin from the checkout's rumblestrip.yml, and
// where in the checkout the command runs; git's line endings there default
// to none.
func TestTheLauncherReadsThePinAndWhereTheCommandRuns(t *testing.T) {
	dir := pinned(t)
	r, err := launch.Load(t.Context(), filepath.Join(dir, "internal"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Pin != pin || r.Prefix != "internal/" || r.Autocrlf != "false" || r.Worktree != "" || r.Submodule {
		t.Errorf("Load = %+v", r)
	}
	if !strings.HasPrefix(r.Container(), "rumblestrip-") || !strings.HasSuffix(r.Container(), "-abababababab") || r.Image() != "ghcr.io/mcreaper/rumblestrip:sha-"+pin {
		t.Errorf("the container %s, the image %s", r.Container(), r.Image())
	}
	if _, err := launch.Load(t.Context(), t.TempDir()); err == nil || err.Error() != "not in a git repository" {
		t.Errorf("outside a repository: %v", err)
	}
	bare := t.TempDir()
	gitIn(t, bare, "init", "-q")
	if _, err := launch.Load(t.Context(), bare); !errors.Is(err, launch.ErrNoPin) {
		t.Errorf("a repository with no pin: %v, want ErrNoPin", err)
	}
}

// WHY: a linked worktree's git directory lies in the main checkout's; a
// submodule's names its working tree by its host path, which the image
// can't reach.
func TestTheLauncherKnowsAWorktreeAndASubmodule(t *testing.T) {
	main := pinned(t)
	wt := filepath.Join(t.TempDir(), "tags")
	gitIn(t, main, "worktree", "add", "-q", wt)
	r, err := launch.Load(t.Context(), wt)
	if err != nil {
		t.Fatal(err)
	}
	common, err := filepath.EvalSymlinks(filepath.Join(main, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := filepath.EvalSymlinks(r.Common)
	if err != nil || got != common || r.Worktree != "worktrees/tags" {
		t.Errorf("the worktree's git directory: %s in %s, want worktrees/tags in %s (%v)", r.Worktree, r.Common, common, err)
	}
	super := t.TempDir()
	gitIn(t, super, "init", "-q")
	gitIn(t, super, "-c", "protocol.file.allow=always", "submodule", "add", "-q", filepath.ToSlash(main), "app")
	sub, err := launch.Load(t.Context(), filepath.Join(super, "app"))
	if err != nil || !sub.Submodule {
		t.Errorf("a submodule: %+v, %v", sub, err)
	}
}
