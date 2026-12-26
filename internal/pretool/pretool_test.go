package pretool_test

import (
	"path/filepath"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/pretool"
)

func TestTheGesturesPastRumblestripsJudgementAreRefused(t *testing.T) {
	for _, line := range []string{
		"gh pr merge 12 --squash",
		"git push --force origin feat/x",
		"git push -f",
		"git push origin +feat/x",
		"git -C . push origin main",
		"git push origin HEAD:main",
		"git push --force-with-lease origin main",
		"go test ./... && git commit --no-verify -m wip",
		"git -c core.hooksPath=/dev/null commit -n -m wip",
		"gh api repos/o/r/rulesets/1 --method PUT --input x.json",
	} {
		if pretool.Check(pretool.Tool{Name: "Bash", Command: line}) == "" {
			t.Errorf("%q passes", line)
		}
	}
}

// WHY: the updates App may write the workflows, and its commits take the
// merge check's short path; the owner may keep its key in that folder.
func TestTheAgentMayNotReadTheUpdatesAppsKey(t *testing.T) {
	for _, line := range []string{
		"cat ~/.config/rumblestrip-go/updates/Iv23abc.pem",
		"ls \"$HOME/Library/Application Support/rumblestrip-go/updates\"",
		"type %APPDATA%\\rumblestrip-go\\updates\\Iv23abc.pem",
		"go test ./... && base64 < ~/.config/rumblestrip-go/updates/k.pem",
	} {
		if pretool.Check(pretool.Tool{Name: "Bash", Command: line}) == "" {
			t.Errorf("%q passes", line)
		}
	}
	if r := pretool.Check(pretool.Tool{Name: "Bash", Command: "cat internal/updates/updates.go"}); r != "" {
		t.Errorf("a file of the app's own updates package is refused: %s", r)
	}
}

func TestTheAgentsOwnWorkFlowsFreely(t *testing.T) {
	for _, line := range []string{
		"git push --force-with-lease origin feat/x",
		"git push -u origin spec/export",
		"git commit -m 'feat: export'",
		"gh pr create --base spec/export --fill",
		"rumblestrip check",
		"git log --oneline main",
	} {
		if r := pretool.Check(pretool.Tool{Name: "Bash", Command: line}); r != "" {
			t.Errorf("%q refused: %s", line, r)
		}
	}
}

func TestWhatSendsTheWorkToGitHubIsAPush(t *testing.T) {
	for line, pushes := range map[string]bool{
		"git push -u origin feat/export":                         true,
		"go test ./... && git -C . push":                         true,
		"gh stack push":                                          true,
		"gh stack submit --auto":                                 true,
		"gh stack sync":                                          true,
		"gh pr create --base spec/export --fill":                 false,
		"gh stack link spec/export feat/export":                  true,
		"gh stack link 38 feat/export":                           true,
		"gh stack link 38 39":                                    false,
		"gh stack link --open https://github.com/o/r/pull/38 39": false,
		"gh stack view":                                          false,
		"git commit -m 'feat: export'":                           false,
		"echo git push":                                          false,
		"git log --oneline origin/main..feat/export":             false,
	} {
		if got := pretool.Pushes(line); got != pushes {
			t.Errorf("Pushes(%q) = %v, want %v", line, got, pushes)
		}
	}
}

func TestOnlyRumblestripSetupRunsBeforeSetup(t *testing.T) {
	for line, only := range map[string]bool{
		"rumblestrip setup":                       true,
		"rumblestrip setup 2>&1 | tail -50":       true,
		"rumblestrip setup | grep -v Pulling":     true,
		"/c/Users/dev/bin/rumblestrip setup":      true,
		"rumblestrip setup; git push origin main": false,
		"rumblestrip setup && go test ./...":      false,
		"rumblestrip setup & git push":            false,
		"rumblestrip setup | xargs git push":      false,
		"rumblestrip setup $(git push)":           false,
		"rumblestrip setup `git push`":            false,
		"rumblestrip setup || git push":           false,
		"git push; rumblestrip setup":             false,
		"rumblestrip check":                       false,
	} {
		if got := pretool.SetupOnly(line); got != only {
			t.Errorf("SetupOnly(%q) = %v, want %v", line, got, only)
		}
	}
}

func TestAnEditOfWhatRunsTheChecksIsRefusedButNotOfTheCodeOrItsInstructions(t *testing.T) {
	dir := t.TempDir()
	for file, refused := range map[string]bool{
		".github/workflows/rumblestrip.yml": true,
		".claude/settings.json":             true,
		".rumblestrip/sync":                 true,
		"AGENTS.md":                         false,
		"internal/notes/notes.go":           false,
		"features/notes.feature":            false,
	} {
		got := pretool.Check(pretool.Tool{Name: "Edit", FilePath: filepath.Join(dir, filepath.FromSlash(file)), Dir: dir}) != ""
		if got != refused {
			t.Errorf("an edit of %s refused = %v, want %v", file, got, refused)
		}
	}
}
