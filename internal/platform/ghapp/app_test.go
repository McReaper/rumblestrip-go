package ghapp_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghapp"
)

// WHY: the plugin evaluates what app env prints before each of the
// agent's commands: a value is one shell word whatever it holds, a quote
// or a space, and nothing in it runs.
func TestExportsQuoteEachValueAsOneShellWord(t *testing.T) {
	got := ghapp.Exports([]string{"GH_TOKEN=ghs_x", "GIT_AUTHOR_NAME=it's $(me)", "EMPTY=", "EQUALS=a=b"})
	want := "export GH_TOKEN='ghs_x'\n" +
		"export GIT_AUTHOR_NAME='it'\\''s $(me)'\n" +
		"export EMPTY=''\n" +
		"export EQUALS='a=b'\n"
	if got != want {
		t.Errorf("Exports = %q, want %q", got, want)
	}
}

// WHY: a clone acts as the App its repository names, with the key this
// machine keeps for it; one that names none is told how to get one.
func TestResolveFindsTheAppTheRepositoryNamesAndTheMachinesKey(t *testing.T) {
	repo, config := inClone(t)
	if err := (&ghapp.App{}).Resolve(t.Context()); !errors.Is(err, ghapp.ErrNoApp) {
		t.Errorf("a repository that names no App: Resolve = %v, want ErrNoApp", err)
	}
	named, err := ghapp.RepoAppFile("Iv1.named")
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(repo, ghapp.RepoFile), named)
	a := &ghapp.App{}
	if err := a.Resolve(t.Context()); err == nil {
		t.Errorf("no key on the machine: Resolve = nil, App %+v", a)
	}
	if _, err := ghapp.SaveKey(config, "Iv1.named", []byte("key")); err != nil {
		t.Fatal(err)
	}
	a = &ghapp.App{}
	if err := a.Resolve(t.Context()); err != nil || a.ClientID != "Iv1.named" || a.Key != ghapp.MachineKey(config, "Iv1.named") {
		t.Errorf("Resolve = %v, App %+v; want the named App and the machine's key", err, a)
	}
}

// WHY: the test runs in a new clone, with a configuration directory of
// its own, which it returns with the clone.
func inClone(t *testing.T) (repo, config string) {
	t.Helper()
	repo, home := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("HOME", home)
	t.Setenv("AppData", home)
	t.Chdir(repo)
	if out, err := exec.CommandContext(t.Context(), "git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	return repo, config
}

func write(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}
