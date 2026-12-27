package proof_test

import (
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/initrepo"
	"github.com/McReaper/rumblestrip-go/internal/update"
)

// WHY: Renovate moves only what its config reads (#50). A tool added to
// tools.txt, or a version to the Dockerfile, that no manager reads would
// stay where it is, and its updates would never come.
func TestRenovateReadsEveryPinnedTool(t *testing.T) {
	parallel(t)
	managers := renovateManagers(t)
	tools := readFile(t, "../tools.txt")
	for line := range strings.Lines(tools) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		read := managers.reading("tools.txt", "\n"+line+"\n")
		if len(read) != 1 {
			t.Errorf("tools.txt: %d of Renovate's managers read %q, want 1", len(read), line)
			continue
		}
		name, version, _ := strings.Cut(strings.ReplaceAll(line, "@", " "), " ")
		if read[0]["currentValue"] != version {
			t.Errorf("tools.txt: Renovate reads %q's version as %q, want %q", name, read[0]["currentValue"], version)
		}
		if strings.Contains(line, "@") {
			checkModule(t, name, read[0]["packageName"])
		}
	}
	dockerfile := readFile(t, "../Dockerfile")
	for _, block := range regexp.MustCompile(`# renovate: [^\n]*\nARG ([A-Z_]+)=[^\n]*\n`).FindAllStringSubmatch(dockerfile, -1) {
		if len(managers.reading("Dockerfile", block[0])) == 0 && !strings.Contains(dockerfile, "FROM ${"+block[1]+"}") {
			t.Errorf("Dockerfile: no manager of Renovate reads %s", block[1])
		}
	}
}

// WHY: the cases pin what they prove on purpose, m8-vulnerable-dep a
// vulnerable version: an update would "fix" the case and the proof would
// lose its violation.
func TestRenovateLeavesTheCasesAlone(t *testing.T) {
	parallel(t)
	var config struct {
		IgnorePaths []string `json:"ignorePaths"`
	}
	readJSON(t, "../renovate.json", &config)
	if !slices.Contains(config.IgnorePaths, "proof/cases/**") {
		t.Errorf("renovate.json's ignorePaths %q leave proof/cases/ to Renovate", config.IgnorePaths)
	}
}

// WHY: Renovate's go datasource looks a module up, not a package: the
// module tools.txt's line names must be the one the installed tool was
// built from.
func checkModule(t *testing.T, pkg, module string) {
	t.Helper()
	bin, err := exec.LookPath(binary(pkg))
	if err != nil {
		t.Errorf("%s isn't on the PATH: %v", binary(pkg), err)
		return
	}
	out, err := exec.CommandContext(t.Context(), "go", "version", "-m", bin).Output()
	if err != nil {
		t.Errorf("go version -m %s: %v", bin, err)
		return
	}
	if !strings.Contains(string(out), "\tmod\t"+module+"\t") {
		t.Errorf("Renovate looks %s up as the module %q, but it was built from another:\n%s", pkg, module, out)
	}
}

// WHY: go install names a binary after its package's last element, less a
// major version's /vN.
func binary(pkg string) string {
	if regexp.MustCompile(`/v[0-9]+$`).MatchString(pkg) {
		pkg = path.Dir(pkg)
	}
	return path.Base(pkg)
}

type renovateManager struct {
	files   []*regexp.Regexp
	matches []*regexp.Regexp
}

type renovateConfig []renovateManager

// WHY: Renovate merges an update only where nothing it changes is the
// owner's to read: the Go modules and the tools, which the proofs judge
// whole. An action's pin runs with the repository's tokens, and a major
// changes an API, so the owner merges those.
func TestRenovateMergesOnlyTheModulesAndTheTools(t *testing.T) {
	parallel(t)
	var config struct {
		Automerge    bool `json:"automerge"`
		PackageRules []struct {
			GroupName        string   `json:"groupName"`
			MatchUpdateTypes []string `json:"matchUpdateTypes"`
			Automerge        bool     `json:"automerge"`
		} `json:"packageRules"`
	}
	readJSON(t, "../renovate.json", &config)
	var merged []string
	for _, r := range config.PackageRules {
		if r.Automerge {
			merged = append(merged, r.GroupName)
		}
		if r.Automerge && slices.Contains(r.MatchUpdateTypes, "major") {
			t.Errorf("renovate.json merges the majors of %q", r.GroupName)
		}
	}
	if config.Automerge || !slices.Equal(merged, []string{"Go modules", "tools"}) {
		t.Errorf("renovate.json merges %q (everything: %t), want the Go modules and the tools alone", merged, config.Automerge)
	}
}

// WHY: Renovate's patterns are JavaScript's, and the ones its config holds
// read the same in Go: /…/ around a file pattern, named groups as (?<…>).
func renovateManagers(t *testing.T) renovateConfig {
	t.Helper()
	var config struct {
		CustomManagers []struct {
			ManagerFilePatterns []string `json:"managerFilePatterns"`
			MatchStrings        []string `json:"matchStrings"`
		} `json:"customManagers"`
	}
	readJSON(t, "../renovate.json", &config)
	var out renovateConfig
	for _, m := range config.CustomManagers {
		var r renovateManager
		for _, f := range m.ManagerFilePatterns {
			r.files = append(r.files, regexp.MustCompile(strings.Trim(f, "/")))
		}
		for _, s := range m.MatchStrings {
			r.matches = append(r.matches, regexp.MustCompile(s))
		}
		out = append(out, r)
	}
	return out
}

// WHY: what each manager that reads file captures from text, by group.
func (c renovateConfig) reading(file, text string) []map[string]string {
	var out []map[string]string
	for _, m := range c {
		if !slices.ContainsFunc(m.files, func(f *regexp.Regexp) bool { return f.MatchString(file) }) {
			continue
		}
		for _, re := range m.matches {
			if got := re.FindStringSubmatch(text); got != nil {
				out = append(out, groups(re, got))
			}
		}
	}
	return out
}

func groups(re *regexp.Regexp, match []string) map[string]string {
	out := map[string]string{}
	for i, name := range re.SubexpNames() {
		if name != "" {
			out[name] = match[i]
		}
	}
	return out
}

// WHY: an app's updates come from Renovate, as Rumblestrip's do: each a
// week after its release, held back until then, the Go modules in one pull
// request, and the pins, Rumblestrip's in every caller with the actions',
// in another. None merges by Renovate or by GitHub's auto-merge:
// Rumblestrip's Merge merges a green update of the modules, and the owner
// merges the pins, which change the CI.
func TestTheAppsRenovateWaitsAWeekAndLeavesThePinsToTheOwner(t *testing.T) {
	parallel(t)
	var config struct {
		MinimumReleaseAge    string   `json:"minimumReleaseAge"`
		InternalChecksFilter string   `json:"internalChecksFilter"`
		EnabledManagers      []string `json:"enabledManagers"`
		Automerge            bool     `json:"automerge"`
		PlatformAutomerge    *bool    `json:"platformAutomerge"`
		PackageRules         []struct {
			MatchManagers []string `json:"matchManagers"`
			MatchDepTypes []string `json:"matchDepTypes"`
			GroupName     string   `json:"groupName"`
			Automerge     bool     `json:"automerge"`
		} `json:"packageRules"`
	}
	decodeJSON(t, initFiles(t)["renovate.json"], &config)
	groups := map[string]string{}
	for _, r := range config.PackageRules {
		if r.Automerge {
			t.Errorf("the app's renovate.json lets Renovate merge %q", r.GroupName)
		}
		for _, m := range r.MatchManagers {
			if r.GroupName != "" && len(r.MatchDepTypes) == 0 {
				groups[m] = r.GroupName
			}
		}
	}
	if config.MinimumReleaseAge != "7 days" || config.InternalChecksFilter != "strict" || config.Automerge || config.PlatformAutomerge != nil {
		t.Errorf("the app's renovate.json waits %q, holds an update back until then: %q, merges everything: %t, asks GitHub's auto-merge: %v", config.MinimumReleaseAge, config.InternalChecksFilter, config.Automerge, config.PlatformAutomerge)
	}
	if !slices.Equal(config.EnabledManagers, []string{"gomod", "github-actions", "custom.regex"}) {
		t.Errorf("the app's renovate.json runs %q, want the Go modules and the pins alone, in the workflows and the settings, the updates the merge check takes as such", config.EnabledManagers)
	}
	if groups["gomod"] == "" || groups["github-actions"] == "" || groups["gomod"] == groups["github-actions"] || groups["custom.regex"] != groups["github-actions"] {
		t.Errorf("the app's renovate.json groups %v, want the Go modules and the pins apart, the settings' with the workflows'", groups)
	}
}

// WHY: Renovate moves Rumblestrip's pin in the Claude Code settings with
// the callers', in their pull request. JSON holds no comment, so the
// settings name the release in the agent's commits, and the app's one
// custom manager reads it with the marketplace's commit, from the
// datasource the callers' pins come from. Its move, each value replaced
// in what it matched, is init's for the next release, and the merge check
// takes it as the bot's update.
func TestTheAppsRenovateMovesThePluginsPinWithTheCallers(t *testing.T) {
	parallel(t)
	from := initrepo.Version{Tag: "v0.2.0", Commit: strings.Repeat("ab", 20)}
	to := initrepo.Version{Tag: "v0.3.0", Commit: strings.Repeat("cd", 20)}
	app := initFilesAt(t, from)
	re := settingsManager(t, app["renovate.json"])
	settings := app[initrepo.SettingsFile]
	got := re.FindAllStringSubmatch(settings, -1)
	if len(got) != 1 || groups(re, got[0])["currentDigest"] != from.Commit || groups(re, got[0])["currentValue"] != from.Tag {
		t.Fatalf("Renovate reads %q in what init writes, want %s at %s once", got, from.Tag, from.Commit)
	}
	moved := strings.Replace(settings, got[0][0], strings.Replace(strings.Replace(got[0][0], from.Tag, to.Tag, 1), from.Commit, to.Commit, 1), 1)
	if want := initFilesAt(t, to)[initrepo.SettingsFile]; moved != want {
		t.Errorf("Renovate moves the settings to\n%s\nwant what init writes for %s\n%s", moved, to.Tag, want)
	}
	bot := update.Commit{SHA: "c1", Author: &update.Account{Login: "owner-updates[bot]"}, Committer: &update.Account{Login: "web-flow"}}
	bot.Commit.Verification.Verified = true
	files := []update.File{{Name: initrepo.SettingsFile, Status: "modified", Patch: patch(t, settings, moved)}}
	if why := update.Why("owner-updates[bot]", []update.Commit{bot}, files); why != "" {
		t.Errorf("the merge check takes Renovate's move for more than an update: %s", why)
	}
}

// WHY: the app's one custom manager, which reads the settings, as the
// package that Renovate looks the callers' pins up as.
func settingsManager(t *testing.T, renovateJSON string) *regexp.Regexp {
	t.Helper()
	var config struct {
		CustomManagers []struct {
			ManagerFilePatterns []string `json:"managerFilePatterns"`
			MatchStrings        []string `json:"matchStrings"`
			DepName             string   `json:"depNameTemplate"`
			Datasource          string   `json:"datasourceTemplate"`
		} `json:"customManagers"`
	}
	decodeJSON(t, renovateJSON, &config)
	if len(config.CustomManagers) != 1 || len(config.CustomManagers[0].MatchStrings) != 1 || len(config.CustomManagers[0].ManagerFilePatterns) != 1 {
		t.Fatalf("the app's renovate.json has custom managers %+v, want one, which reads the settings", config.CustomManagers)
	}
	m := config.CustomManagers[0]
	if !regexp.MustCompile(strings.Trim(m.ManagerFilePatterns[0], "/")).MatchString(initrepo.SettingsFile) || m.DepName != "McReaper/rumblestrip-go" || m.Datasource != "github-tags" {
		t.Errorf("the app's custom manager reads %q as %s from %s, want %s as McReaper/rumblestrip-go from github-tags", m.ManagerFilePatterns, m.DepName, m.Datasource, initrepo.SettingsFile)
	}
	return regexp.MustCompile(m.MatchStrings[0])
}

// WHY: the diff GitHub gives of a file a pull request changes: its hunks.
func patch(t *testing.T, before, after string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{"before": before, "after": after} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), "git", "diff", "--no-index", "--no-color", "before", "after")
	cmd.Dir = dir
	out, err := cmd.Output()
	if exitCode(err) != 1 {
		t.Fatalf("git diff: %v\n%s", err, out)
	}
	_, hunks, _ := strings.Cut(string(out), "\n@@")
	return "@@" + hunks
}

// WHY: an app's Renovate runs every night, from Rumblestrip's workflow at
// the commit rumblestrip.yml pins, as the owner's updates App: the caller
// grants nothing and passes that App's secrets alone, and the workflow has
// GitHub sign the bot's commits, the only ones the merge check takes as an
// update.
func TestTheAppsRenovateRunsEveryNightAsTheUpdatesApp(t *testing.T) {
	parallel(t)
	caller := "../internal/initrepo/files/rumblestrip-renovate.yml"
	on, js, _ := strings.Cut(readFile(t, caller), "\njobs:\n")
	if !strings.Contains(on, "\n  schedule:\n") || strings.Contains(on, "pull_request") || !strings.Contains(on, "\npermissions: {}\n") {
		t.Errorf("%s runs on more than a schedule, or grants something:\n%s", caller, on)
	}
	for _, want := range []string{
		"uses: McReaper/rumblestrip-go/.github/workflows/rumblestrip-renovate.yml@{{.Commit}} # {{.Tag}}\n",
		"      RENOVATE_APP_CLIENT_ID: ${{\"{{\"}} secrets.RENOVATE_APP_CLIENT_ID }}\n",
		"      RENOVATE_APP_KEY: ${{\"{{\"}} secrets.RENOVATE_APP_KEY }}\n",
	} {
		if !strings.Contains(js, want) {
			t.Errorf("%s lacks %q:\n%s", caller, want, js)
		}
	}
	if strings.Count(js, "secrets.") != 2 || strings.Contains(js, "inherit") || strings.Contains(js, "permissions") {
		t.Errorf("%s passes more than the updates App's secrets, or grants something:\n%s", caller, js)
	}
	renovate := jobs(t, "../.github/workflows/rumblestrip-renovate.yml")["renovate"]
	for _, want := range []string{
		"client-id: ${{ secrets.RENOVATE_APP_CLIENT_ID }}\n",
		"private-key: ${{ secrets.RENOVATE_APP_KEY }}\n",
		"token: ${{ steps.app.outputs.token }}\n",
		"RENOVATE_PLATFORM_COMMIT: enabled\n",
		"RENOVATE_ONBOARDING: \"false\"\n",
		"RENOVATE_REQUIRE_CONFIG: required\n",
	} {
		if !strings.Contains(renovate, want) {
			t.Errorf("rumblestrip-renovate.yml's job lacks %q", want)
		}
	}
	if strings.Contains(renovate, "github.token") || strings.Contains(renovate, "\n    permissions:") {
		t.Errorf("rumblestrip-renovate.yml's job acts with the workflow's own token:\n%s", renovate)
	}
}

// WHY: no app runs rumblestrip-renovate.yml before a release; Rumblestrip's
// own renovate.yml runs its steps every night, so a step that breaks
// breaks here first.
func TestRumblestripsNightlyRenovateRunsTheAppsSteps(t *testing.T) {
	parallel(t)
	steps := func(path string) string {
		_, body, ok := strings.Cut(jobs(t, path)["renovate"], "\n    steps:\n")
		if !ok {
			t.Fatalf("%s's renovate job has no steps", path)
		}
		comment := regexp.MustCompile(`(?m)^\s*#.*\n`)
		return comment.ReplaceAllString(body, "")
	}
	if own, apps := steps("../.github/workflows/renovate.yml"), steps("../.github/workflows/rumblestrip-renovate.yml"); own != apps {
		t.Errorf("renovate.yml's steps differ from rumblestrip-renovate.yml's:\n%s\nwant\n%s", own, apps)
	}
}
