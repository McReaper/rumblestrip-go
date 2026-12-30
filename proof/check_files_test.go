package proof_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/initrepo"
)

// WHY: pip installs zizmor outside the PATH on Windows; rumblestrip check finds it
// on the PATH like every tool, so the proof puts it there.
func withZizmor(t *testing.T) {
	t.Helper()
	if p := os.Getenv("ZIZMOR"); p != "" {
		t.Setenv("PATH", filepath.Dir(p)+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
}

// WHY: an app's CI runs rumblestrip check alone; a workflow, a script or a secret
// the Go gates never read must fail it too. The cases' .shellcheckrc and
// zizmor.yml would silence the findings asserted here, and so would the
// comments added on their lines: the tools read none of them.
func TestCheckFailsOnAWorkflowAScriptAndASecret(t *testing.T) {
	withZizmor(t)
	dir := changeOf(t, caseNamed(t, "ci-workflow"))
	for _, name := range []string{"sh-script", "s1-secrets"} {
		apply(t, caseNamed(t, name), dir)
	}
	markLines(t, dir,
		mark{".github/workflows/ci.yml", 13, " # zizmor: ignore[template-injection]"},
		mark{"internal/notes/internal/add/config.go", 3, " // gitleaks:allow"})
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "a workflow, a script and a secret")
	out, code := runRumblestrip(t, dir, "check", "--base", "base", "--race=false")
	for _, want := range []string{
		"FAIL actionlint\n", "is potentially untrusted",
		"FAIL zizmor\n", "template-injection: code injection via template expansion",
		"FAIL shellcheck\n", "SC2086",
		"FAIL gitleaks\n", "internal/notes/internal/add/config.go:3: generic-api-key",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rumblestrip check lacks %q", want)
		}
	}
	if code != 1 {
		t.Errorf("exit %d", code)
	}
	if t.Failed() {
		t.Log(out)
	}
}

// WHY: a comment on a secret's line would put the secret in the diff of
// the change that writes it, which Rumblestrip's own gitleaks scans; so
// the comments go on the cases' lines here.
type mark struct {
	file string
	line int
	text string
}

func markLines(t *testing.T, dir string, marks ...mark) {
	t.Helper()
	for _, m := range marks {
		path := filepath.Join(dir, filepath.FromSlash(m.file))
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(data), "\n")
		lines[m.line-1] += m.text
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// WHY: git applies a .gitattributes file in any directory, and "*.go -diff"
// makes it print "Binary files differ" for a Go file: a scan of git's diff
// would miss a secret in one, committed or staged.
func TestTheSecretsCheckReadsPastGitattributes(t *testing.T) {
	parallel(t)
	for _, commit := range []bool{true, false} {
		dir := changeOf(t, caseNamed(t, "guard-nested-attributes"))
		apply(t, caseNamed(t, "s1-secrets"), dir)
		gitIn(t, dir, "add", "-A")
		if commit {
			gitIn(t, dir, "commit", "-q", "-m", "a secret")
		}
		out, code := runRumblestrip(t, dir, "check", "--only", "gitleaks", "--base", "base")
		if code != 1 || !strings.Contains(out, "internal/notes/internal/add/config.go:3: generic-api-key") {
			t.Errorf("a secret under *.go -diff, committed %t: exit %d\n%s", commit, code, out)
		}
	}
}

// WHY: an app keeps rumblestrip.yml, rumblestrip-approval.yml and
// rumblestrip-renovate.yml, pinned to a rumblestrip version; once that
// version needs them otherwise, a permission more or a file more, the
// app's own check says so and rumblestrip init writes them again. Its
// settings pin the plugin at the same version, or the agent's hooks and
// rules are another Rumblestrip's: init moves that pin. Its renovate.json
// moves that pin with the workflows', or the next release leaves it
// behind: the gate says what it lacks.
func TestCheckFailsOnAWorkflowItsRumblestripVersionWouldNotWrite(t *testing.T) {
	withZizmor(t)
	for _, c := range []struct {
		name string
		edit func(t *testing.T, dir string)
		says string
	}{
		{"a permission dropped", func(t *testing.T, dir string) {
			t.Helper()
			ci := filepath.Join(dir, ".github", "workflows", "rumblestrip.yml")
			data, err := os.ReadFile(ci)
			if err != nil {
				t.Fatal(err)
			}
			trimmed := strings.Replace(string(data), "      statuses: write # the owner's approval\n", "", 1)
			if err := os.WriteFile(ci, []byte(trimmed), 0o600); err != nil {
				t.Fatal(err)
			}
		}, ".github/workflows/rumblestrip.yml:1: rumblestrip-files: T2: it differs from the one this Rumblestrip version writes"},
		{"the approval's workflow gone", func(t *testing.T, dir string) {
			t.Helper()
			if err := os.Remove(filepath.Join(dir, ".github", "workflows", "rumblestrip-approval.yml")); err != nil {
				t.Fatal(err)
			}
		}, ".github/workflows/rumblestrip-approval.yml:1: rumblestrip-files: T2: this Rumblestrip version writes it and the repository has none"},
		{"Renovate's caller gone", func(t *testing.T, dir string) {
			t.Helper()
			if err := os.Remove(filepath.Join(dir, ".github", "workflows", "rumblestrip-renovate.yml")); err != nil {
				t.Fatal(err)
			}
		}, ".github/workflows/rumblestrip-renovate.yml:1: rumblestrip-files: T2: this Rumblestrip version writes it and the repository has none"},
		{"the updates bot unnamed", func(t *testing.T, dir string) {
			t.Helper()
			ci := filepath.Join(dir, ".github", "workflows", "rumblestrip.yml")
			data, err := os.ReadFile(ci)
			if err != nil {
				t.Fatal(err)
			}
			trimmed := strings.Replace(string(data), "      updates-bot: octo-updates[bot]\n", "", 1)
			if err := os.WriteFile(ci, []byte(trimmed), 0o600); err != nil {
				t.Fatal(err)
			}
		}, ".github/workflows/rumblestrip.yml:1: rumblestrip-files: T2: rumblestrip.yml names no updates bot"},
		{"the plugin at another release", func(t *testing.T, dir string) {
			t.Helper()
			older := initFilesAt(t, initrepo.Version{Tag: "v0.1.0", Commit: strings.Repeat("cd", 20)})[initrepo.SettingsFile]
			if err := os.WriteFile(filepath.Join(dir, ".claude", "settings.json"), []byte(older), 0o600); err != nil {
				t.Fatal(err)
			}
		}, ".claude/settings.json:1: rumblestrip-files: T2: it pins the plugin at v0.1.0 (cdcdcdc), and the workflows Rumblestrip at v0.2.0 (abababa): run rumblestrip init, which moves it to theirs"},
		{"Renovate blind to the settings", func(t *testing.T, dir string) {
			t.Helper()
			blind := `{"packageRules": [{"matchManagers": ["github-actions"], "groupName": "pins"}]}`
			if err := os.WriteFile(filepath.Join(dir, "renovate.json"), []byte(blind), 0o600); err != nil {
				t.Fatal(err)
			}
		}, "renovate.json:1: rumblestrip-files: T2: it lacks the manager that moves the plugin's pin in .claude/settings.json: copy it from the renovate.json rumblestrip init writes, or delete it and run rumblestrip init"},
		{"the settings gone", func(t *testing.T, dir string) {
			t.Helper()
			if err := os.Remove(filepath.Join(dir, ".claude", "settings.json")); err != nil {
				t.Fatal(err)
			}
		}, ".claude/settings.json:1: rumblestrip-files: T2: this Rumblestrip version writes it and the repository has none"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := changeOf(t, trialCase{name: "no change"})
			fs, err := initrepo.Files(initrepo.Options{Version: initrepo.Version{Tag: "v0.2.0", Commit: strings.Repeat("ab", 20)}, Owner: "octo", OwnerEmail: "1+octo@users.noreply.github.com", UpdatesBot: "octo-updates[bot]"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := initrepo.Write(dir, fs); err != nil {
				t.Fatal(err)
			}
			if out, code := runRumblestrip(t, dir, "check", "--only", "rumblestrip-files,actionlint,zizmor"); code != 0 {
				t.Fatalf("what rumblestrip init wrote: exit %d\n%s", code, out)
			}
			c.edit(t, dir)
			out, code := runRumblestrip(t, dir, "check", "--only", "rumblestrip-files")
			if code != 1 || !strings.Contains(out, "FAIL rumblestrip files\n") || !strings.Contains(out, c.says) {
				t.Errorf("exit %d\n%s", code, out)
			}
		})
	}
}
