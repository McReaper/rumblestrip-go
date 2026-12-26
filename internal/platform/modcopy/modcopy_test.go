package modcopy_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/modcopy"
)

// WHY: a test that runs a script of the module fails on a copy that lost
// its executable bit, and go-mutesting counts a failing test as a kill.
func TestTheCopyKeepsEachFilesMode(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.CommandContext(t.Context(), "git", "init", "-q")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	modes := map[string]os.FileMode{"run.sh": 0o755, "notes.txt": 0o644}
	for name, mode := range modes {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x\n"), mode); err != nil {
			t.Fatal(err)
		}
	}
	work, err := modcopy.Copy(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(work); err != nil {
			t.Error(err)
		}
	})
	for name := range modes {
		if want, got := modeOf(t, filepath.Join(dir, name)), modeOf(t, filepath.Join(work, name)); got != want {
			t.Errorf("%s: the copy's mode is %v, want %v", name, got, want)
		}
	}
}

func modeOf(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}
