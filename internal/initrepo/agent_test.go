package initrepo_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/initrepo"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapp"
)

// WHY: the test runs in a new clone, whose machine keeps the keys of the
// Apps it names, in a configuration directory of its own.
func cloneKeeping(t *testing.T, keys ...string) string {
	t.Helper()
	repo, home := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("HOME", home)
	t.Setenv("AppData", home)
	t.Setenv("RUMBLESTRIP_APP_KEY", "")
	t.Chdir(repo)
	if out, err := exec.CommandContext(t.Context(), "git", "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range keys {
		if _, err := ghapp.SaveKey(config, id, []byte("key")); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

func agentID(t *testing.T, given string) (string, error) {
	t.Helper()
	app, err := initrepo.AgentApp(t.Context(), &strings.Builder{}, initrepo.Agent{ClientID: given, Owner: "octo"})
	if err != nil {
		return "", err
	}
	return app.ClientID, nil
}

// WHY: one App acts in every repository of its owner: the one init is
// given, else the one the repository names, else the one whose key the
// machine keeps; with several, the owner says which.
func TestTheAgentsAppIsTheOneGivenNamedOrKept(t *testing.T) {
	cloneKeeping(t, "Iv1.given", "Iv1.other")
	if id, err := agentID(t, "Iv1.given"); err != nil || id != "Iv1.given" {
		t.Errorf("an App given: %q, %v", id, err)
	}
	if _, err := agentID(t, ""); err == nil || !strings.Contains(err.Error(), "several Apps, Iv1.given, Iv1.other: name the one") {
		t.Errorf("two keys and no App named: %v, want the owner asked which", err)
	}
	cloneKeeping(t, "Iv1.kept")
	if id, err := agentID(t, ""); err != nil || id != "Iv1.kept" {
		t.Errorf("one key kept: %q, %v", id, err)
	}
	repo := cloneKeeping(t, "Iv1.named", "Iv1.other")
	named, err := ghapp.RepoAppFile("Iv1.named")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, filepath.Dir(ghapp.RepoFile)), 0o750); err != nil {
		t.Fatal(err)
	}
	writeIn(t, filepath.Join(repo, ghapp.RepoFile), string(named))
	if id, err := agentID(t, ""); err != nil || id != "Iv1.named" {
		t.Errorf("the App the repository names: %q, %v", id, err)
	}
}

// WHY: init says what became of each file, and what it left as it is.
func TestTheReportSaysWhatBecameOfEachFile(t *testing.T) {
	r := initrepo.Report{
		Written: []string{"a"}, Same: []string{"b"}, Repinned: []string{"c"}, Updated: []string{"d"},
		Kept: []string{"e"}, Removed: []string{"f"}, Held: []string{"g", "h"}, HeldBy: "the owner's CODEOWNERS",
	}
	want := "written: a\nalready Rumblestrip's: b\nmoved to Rumblestrip's pin, its only change: c\n" +
		"given what Rumblestrip needs in it, the rest kept: d\n" +
		"kept, it differs from Rumblestrip's: e (delete it and run rumblestrip init again to take Rumblestrip's)\n" +
		"removed, Rumblestrip no longer keeps it: f\n" +
		"left as they are, and not written if missing: g, h, as the owner's CODEOWNERS\n"
	if got := r.Lines(); got != want {
		t.Errorf("Lines = %q, want %q", got, want)
	}
}
