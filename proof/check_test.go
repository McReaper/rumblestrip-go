package proof_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/guard"
)

func runRumblestrip(t *testing.T, dir string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), built(t, "rumblestrip"), args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	if exitCode(err) != 1 {
		t.Fatalf("rumblestrip %v: %v\n%s", args, err, out)
	}
	return string(out), 1
}

// WHY: the gates build the code for the systems the guard lets an app
// target, and for no other list: a flag that narrowed them would judge a
// Windows file the guard accepts on Linux alone.
func TestCheckBuildsForTheSystemsTheGuardAllows(t *testing.T) {
	if out, code := runRumblestrip(t, t.TempDir(), "check", "--list", "--goos", "linux"); code != 1 || !strings.Contains(out, "unknown flag: --goos") {
		t.Errorf("rumblestrip check --goos linux: exit %d, want the flag refused\n%s", code, out)
	}
	out, _ := runRumblestrip(t, t.TempDir(), "check", "--list")
	for _, goos := range guard.Systems() {
		if !strings.Contains(out, "golangci-lint-"+goos+"\t") {
			t.Errorf("rumblestrip check --list lacks golangci-lint-%s:\n%s", goos, out)
		}
	}
}

// WHY: crash tests ran a local check.sh that missed a gate CI ran; rumblestrip
// check is the one command for both, so it must run every gate and fail on
// any of them.
func TestCheckRunsEveryGateAndFailsOnAny(t *testing.T) {
	withZizmor(t)
	gates := []string{
		"golangci-lint (linux)", "rumblestrip-vet (linux)", "golangci-lint (windows)", "rumblestrip-vet (windows)",
		"go-arch-lint", "sweep", "deadcode", "nilaway", "dependencies", "go test", "spec", "guard",
		"actionlint", "zizmor", "shellcheck", "psscriptanalyzer", "gitleaks", "rumblestrip files",
	}
	out, code := runRumblestrip(t, changeOf(t, trialCase{name: "no change"}), "check", "--base", "base", "--race=false")
	if code != 0 || !strings.Contains(out, "rumblestrip check: every gate passes") {
		t.Fatalf("a normal change: exit %d\n%s", code, out)
	}
	for _, g := range gates {
		if !strings.Contains(out, "ok   "+g+"\n") {
			t.Errorf("gate %s did not run or did not pass:\n%s", g, out)
		}
	}
	out, code = runRumblestrip(t, changeOf(t, caseNamed(t, "m5-only-tests")), "check", "--base", "base", "--race=false")
	if code != 1 || !strings.Contains(out, "FAIL sweep\n") || !strings.Contains(out, "Oldest is reached by tests only") {
		t.Errorf("a method only tests reach: exit %d\n%s", code, out)
	}
}

// WHY: every gate runs unless the repository's owner turns it off, in a
// file of the harness, saying why (ADR 11). The check names it off and
// why, so it never reads as passed; a gate the file names must exist.
func TestCheckSkipsTheGatesTheOwnerTurnedOff(t *testing.T) {
	dir := overlay(t, caseNamed(t, "e1-boundaries"))
	if _, code := runRumblestrip(t, dir, "check", "--only", "go-arch-lint"); code != 1 {
		t.Fatalf("the layout's violations: exit %d, want 1", code)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".rumblestrip"), 0o750); err != nil {
		t.Fatal(err)
	}
	write := func(content string) {
		if err := os.WriteFile(filepath.Join(dir, ".rumblestrip", "gates.json"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"off": {"go-arch-lint": "laid out by command, not by module"}}`)
	out, code := runRumblestrip(t, dir, "check", "--only", "go-arch-lint")
	if code != 0 || !strings.Contains(out, "off  go-arch-lint: turned off by the owner: laid out by command, not by module\n") {
		t.Errorf("a gate turned off: exit %d\n%s", code, out)
	}
	write(`{"off": {"archtest": "gone"}}`)
	if out, code := runRumblestrip(t, dir, "check", "--only", "go-arch-lint"); code == 0 || !strings.Contains(out, `turns off "archtest", which is no gate`) {
		t.Errorf("a gate that doesn't exist: exit %d\n%s", code, out)
	}
	write(`{"off": {"go-arch-lint": " "}}`)
	if out, code := runRumblestrip(t, dir, "check", "--only", "go-arch-lint"); code == 0 || !strings.Contains(out, "turns off go-arch-lint without saying why") {
		t.Errorf("a gate turned off without a reason: exit %d\n%s", code, out)
	}
}
