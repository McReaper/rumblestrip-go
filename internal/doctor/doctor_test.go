package doctor_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/doctor"
	"github.com/McReaper/rumblestrip-go/internal/initrepo"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
)

type fakeGitHub map[string]string

func (f fakeGitHub) Call(_ context.Context, r ghapi.Request) ([]byte, error) {
	body, ok := f[r.Method+" "+r.Path]
	if !ok {
		return nil, errors.New("HTTP 404: Not Found")
	}
	return []byte(body), nil
}

const commit = "0123456789abcdef0123456789abcdef01234567"

// WHY: the Claude Code settings init writes, pinning the plugin at commit
// and release.
func settings(t *testing.T, commit, release string) string {
	t.Helper()
	fs, err := initrepo.Files(initrepo.Options{Version: initrepo.Version{Tag: release, Commit: commit}, Owner: "octo", OwnerEmail: "1+octo@users.noreply.github.com", UpdatesBot: "octo-updates[bot]"})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fs {
		if f.Path == initrepo.SettingsFile {
			return string(f.Content)
		}
	}
	t.Fatal("init writes no settings")
	return ""
}

// WHY: a repository init set up whole: the App named, Renovate's caller
// and config, the plugin at the pin, both Apps' secrets, the ruleset as
// init writes it, push protection on, and a published pin.
func whole(t *testing.T) (fakeGitHub, string) {
	t.Helper()
	dir := t.TempDir()
	renovate, err := os.ReadFile("../initrepo/files/renovate.json")
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		".rumblestrip/app.json":                      `{"client_id": "Iv23abc"}`,
		".github/workflows/rumblestrip.yml":          "    uses: McReaper/rumblestrip-go/.github/workflows/rumblestrip-check.yml@" + commit + " # v1.0.0\n      updates-bot: octo-updates[bot]\n",
		".github/workflows/rumblestrip-renovate.yml": "    uses: McReaper/rumblestrip-go/.github/workflows/rumblestrip-renovate.yml@" + commit + " # v1.0.0\n",
		"renovate.json":                              string(renovate),
		".claude/settings.json":                      settings(t, commit, "v1.0.0"),
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ruleset, err := os.ReadFile("../initrepo/files/ruleset.json")
	if err != nil {
		t.Fatal(err)
	}
	return fakeGitHub{
		get("/actions/secrets"): `{"secrets": [{"name": "RUMBLESTRIP_APP_CLIENT_ID"}, {"name": "RUMBLESTRIP_APP_KEY"}, {"name": "RENOVATE_APP_CLIENT_ID"}, {"name": "RENOVATE_APP_KEY"}]}`,
		get("/rulesets"):        `[{"id": 7, "name": "main: a change merges once its checks pass and the owner approved what is theirs"}]`,
		get("/rulesets/7"):      string(ruleset),
		get(""):                 `{"security_and_analysis": {"secret_scanning_push_protection": {"status": "enabled"}}}`,
		"GET apps/octo-updates": `{"slug": "octo-updates", "client_id": "Iv9updates"}`,
	}, dir
}

// WHY: a repository as doctor sees it: GitHub's answers, its clone, and
// whether the registry holds the pin's image.
type trial struct {
	api       fakeGitHub
	dir       string
	published bool
}

func run(t *testing.T, tr trial) []doctor.Line {
	t.Helper()
	return doctor.Run(t.Context(), doctor.Repository{Name: "o/r", Dir: tr.dir, API: tr.api, Published: func(_ context.Context, tag string) (bool, error) {
		return tr.published && tag == "sha-"+commit, nil
	}})
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func remove(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

func get(path string) string { return "GET repos/o/r" + path }

func TestDoctorFindsNothingInARepositoryInitSetUpWhole(t *testing.T) {
	api, dir := whole(t)
	for _, l := range run(t, trial{api, dir, true}) {
		if !l.OK {
			t.Errorf("a whole repository: %s", l.Text)
		}
	}
}

// WHY: each piece missing is a pull request that would run into it; doctor
// names that piece, and what to run, and passes the rest.
func TestDoctorNamesEachMissingPieceAndWhatToRun(t *testing.T) {
	for want, breakIt := range map[string]func(*testing.T, fakeGitHub, string){
		"names none, so the agent can't act as one": func(t *testing.T, _ fakeGitHub, dir string) {
			t.Helper()
			remove(t, filepath.Join(dir, ".rumblestrip/app.json"))
		},
		"RUMBLESTRIP_APP_KEY missing, so Rumblestrip can't merge": func(_ *testing.T, api fakeGitHub, _ string) {
			api[get("/actions/secrets")] = `{"secrets": [{"name": "RUMBLESTRIP_APP_CLIENT_ID"}, {"name": "RENOVATE_APP_CLIENT_ID"}, {"name": "RENOVATE_APP_KEY"}]}`
		},
		"RENOVATE_APP_CLIENT_ID missing, so Renovate can't run": func(_ *testing.T, api fakeGitHub, _ string) {
			api[get("/actions/secrets")] = `{"secrets": [{"name": "RUMBLESTRIP_APP_CLIENT_ID"}, {"name": "RUMBLESTRIP_APP_KEY"}, {"name": "RENOVATE_APP_KEY"}]}`
		},
		"no .github/workflows/rumblestrip-renovate.yml, so Renovate proposes none": func(t *testing.T, _ fakeGitHub, dir string) {
			t.Helper()
			remove(t, filepath.Join(dir, ".github/workflows/rumblestrip-renovate.yml"))
		},
		"no renovate.json, so Renovate proposes none": func(t *testing.T, _ fakeGitHub, dir string) {
			t.Helper()
			remove(t, filepath.Join(dir, "renovate.json"))
		},
		".github/dependabot.yml is still there, so Dependabot proposes every update Renovate does": func(t *testing.T, _ fakeGitHub, dir string) {
			t.Helper()
			write(t, filepath.Join(dir, ".github/dependabot.yml"), "version: 2\n")
		},
		"names no updates bot": func(t *testing.T, _ fakeGitHub, dir string) {
			t.Helper()
			write(t, filepath.Join(dir, ".github/workflows/rumblestrip.yml"), "    uses: McReaper/rumblestrip-go/.github/workflows/rumblestrip-check.yml@"+commit+" # v1.0.0\n")
		},
		"GitHub knows no App by that name": func(_ *testing.T, api fakeGitHub, _ string) {
			delete(api, "GET apps/octo-updates")
		},
		"the agent's App's bot, as the updates bot": func(_ *testing.T, api fakeGitHub, _ string) {
			api["GET apps/octo-updates"] = `{"slug": "octo-updates", "client_id": "Iv23abc"}`
		},
		"GitHub enforces none of Rumblestrip's rules": func(_ *testing.T, api fakeGitHub, _ string) {
			api[get("/rulesets")] = `[]`
		},
		"also requires rumblestrip, which Merge doesn't": func(_ *testing.T, api fakeGitHub, _ string) {
			api[get("/rulesets/7")] = withCheck(api[get("/rulesets/7")], "rumblestrip")
		},
		"doesn't refuse a push that holds a secret": func(_ *testing.T, api fakeGitHub, _ string) {
			api[get("")] = `{"security_and_analysis": {}}`
		},
		"whose image Rumblestrip never published": nil,
		"no .github/workflows/rumblestrip.yml: run rumblestrip init": func(t *testing.T, _ fakeGitHub, dir string) {
			t.Helper()
			remove(t, filepath.Join(dir, ".github/workflows/rumblestrip.yml"))
		},
		"no .claude/settings.json, so Claude Code doesn't turn Rumblestrip's plugin on: run rumblestrip init": func(t *testing.T, _ fakeGitHub, dir string) {
			t.Helper()
			remove(t, filepath.Join(dir, ".claude/settings.json"))
		},
		"renovate.json: it doesn't move the plugin's pin in .claude/settings.json with the workflows' pins: run rumblestrip init": func(t *testing.T, _ fakeGitHub, dir string) {
			t.Helper()
			write(t, filepath.Join(dir, "renovate.json"), `{"packageRules": [{"matchManagers": ["github-actions"], "groupName": "pins"}]}`)
		},
		"it pins the plugin at v0.9.0 (abababa), and the workflows Rumblestrip at v1.0.0 (0123456): run rumblestrip init": func(t *testing.T, _ fakeGitHub, dir string) {
			t.Helper()
			write(t, filepath.Join(dir, ".claude/settings.json"), settings(t, strings.Repeat("ab", 20), "v0.9.0"))
		},
	} {
		api, dir := whole(t)
		if breakIt != nil {
			breakIt(t, api, dir)
		}
		var failing []string
		for _, l := range run(t, trial{api, dir, breakIt != nil}) {
			if !l.OK {
				failing = append(failing, l.Text)
			}
		}
		if len(failing) != 1 || !strings.Contains(failing[0], want) {
			t.Errorf("want one line saying %q, got %q", want, failing)
		}
	}
}

// WHY: Rumblestrip's own ruleset requires ci.yml's job too; Check waits for
// it when rumblestrip.yml names the workflow, so it holds the merge no more.
func TestDoctorTakesARequiredCheckCheckWaitsFor(t *testing.T) {
	api, dir := whole(t)
	api[get("/rulesets/7")] = withCheck(api[get("/rulesets/7")], "rumblestrip")
	caller := filepath.Join(dir, ".github/workflows/rumblestrip.yml")
	data, err := os.ReadFile(caller)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(caller, append(data, []byte("      wait-for-workflow: .github/workflows/ci.yml\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, l := range run(t, trial{api, dir, true}) {
		if !l.OK {
			t.Errorf("a required check Check waits for: %s", l.Text)
		}
	}
}

func withCheck(ruleset, context string) string {
	return strings.Replace(ruleset, `"required_status_checks": [`, `"required_status_checks": [{ "context": "`+context+`" }, `, 1)
}
