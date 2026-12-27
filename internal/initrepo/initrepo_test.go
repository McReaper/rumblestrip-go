package initrepo_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/McReaper/rumblestrip-go/internal/initrepo"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapp"
)

const commit = "0123456789abcdef0123456789abcdef01234567"

func files(t *testing.T) map[string]string {
	t.Helper()
	fs, err := initrepo.Files(initrepo.Options{Version: initrepo.Version{Tag: "v0.2.0", Commit: commit}, Owner: "octo", OwnerEmail: "1+octo@users.noreply.github.com", UpdatesBot: "octo-updates[bot]"})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range fs {
		out[f.Path] = string(f.Content)
	}
	return out
}

func TestTheFilesPinRumblestripNameTheOwnerAndTurnThePluginOn(t *testing.T) {
	got := files(t)
	for path, want := range map[string]string{
		".github/workflows/rumblestrip.yml":          "uses: McReaper/rumblestrip-go/.github/workflows/rumblestrip-check.yml@" + commit + " # v0.2.0\n    with:\n      owner: octo\n",
		".github/workflows/rumblestrip-approval.yml": "uses: McReaper/rumblestrip-go/.github/workflows/rumblestrip-approval.yml@" + commit + " # v0.2.0\n",
		".github/workflows/rumblestrip-renovate.yml": "uses: McReaper/rumblestrip-go/.github/workflows/rumblestrip-renovate.yml@" + commit + " # v0.2.0\n",
	} {
		if !strings.Contains(got[path], want) {
			t.Errorf("%s lacks %q:\n%s", path, want, got[path])
		}
	}
	for _, line := range []string{"/.github/ @octo\n", "/AGENTS.md @octo\n"} {
		if !strings.Contains(got[".github/CODEOWNERS"], line) {
			t.Errorf("CODEOWNERS lacks %q:\n%s", line, got[".github/CODEOWNERS"])
		}
	}
	var settings struct {
		EnabledPlugins map[string]bool `json:"enabledPlugins"`
		Permissions    struct {
			Deny []string `json:"deny"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal([]byte(got[".claude/settings.json"]), &settings); err != nil || !settings.EnabledPlugins["rumblestrip@rumblestrip-go"] || !slices.Contains(settings.Permissions.Deny, "Bash(gh pr merge *)") {
		t.Errorf("settings.json: %+v, %v", settings, err)
	}
	if !strings.Contains(got[".github/workflows/rumblestrip.yml"], "\n      updates-bot: octo-updates[bot]\n") {
		t.Errorf("rumblestrip.yml doesn't name the updates App's bot to the merge check:\n%s", got[".github/workflows/rumblestrip.yml"])
	}
	for path, content := range got {
		if strings.Contains(strings.ToLower(content), "dependabot") {
			t.Errorf("%s still names Dependabot, which Renovate replaces:\n%s", path, content)
		}
	}
}

// WHY: the plugin's hooks, rules and skills are Rumblestrip's at the
// version the workflows pin: the settings name its marketplace at the
// pinned commit, and the agent's commits name the release, which Renovate
// moves the pin by. Auto-update stays on: it moves the installed plugin
// when the pin moves, and a marketplace at a commit never past it.
func TestTheSettingsPinThePluginWhereTheWorkflowsPinRumblestrip(t *testing.T) {
	settings := files(t)[initrepo.SettingsFile]
	if got, err := initrepo.PluginPin([]byte(settings)); err != nil || got != (initrepo.Version{Tag: "v0.2.0", Commit: commit}) {
		t.Errorf("PluginPin = %+v, %v", got, err)
	}
	var s struct {
		Marketplaces map[string]struct {
			AutoUpdate bool `json:"autoUpdate"`
		} `json:"extraKnownMarketplaces"`
	}
	if err := json.Unmarshal([]byte(settings), &s); err != nil || len(s.Marketplaces) != 1 || !s.Marketplaces["rumblestrip-go"].AutoUpdate {
		t.Errorf("settings.json's marketplaces: %+v, %v", s, err)
	}
}

// WHY: the files gate and doctor say what holds the plugin away from the
// workflows' pin, and what to run: init moves a pin, and writes settings
// that name no Rumblestrip marketplace again once deleted.
func TestPluginWhySaysWhyTheSettingsPinThePluginElsewhere(t *testing.T) {
	settings := files(t)[initrepo.SettingsFile]
	older := ""
	for _, f := range versionFiles(t, "v0.1.0", strings.Repeat("ab", 20)) {
		if f.Path == initrepo.SettingsFile {
			older = string(f.Content)
		}
	}
	for name, c := range map[string]struct{ settings, says string }{
		"init's":                    {settings, ""},
		"an older release":          {older, "it pins the plugin at v0.1.0 (abababa), and the workflows Rumblestrip at v0.2.0 (0123456): run rumblestrip init, which moves it to theirs"},
		"an older init's, no ref":   {strings.Replace(settings, `, "ref": "`+commit+`"`, "", 1), "names no commit for the plugin's marketplace (its ref), or no release in the agent's commits (Built-with: Rumblestrip <tag> <url>): run rumblestrip init, which pins it"},
		"no release in the trailer": {strings.Replace(settings, "Rumblestrip v0.2.0 <", "Rumblestrip <", 1), "no release in the agent's commits"},
		"a branch for a ref":        {strings.Replace(settings, commit, "main", 1), "names no commit for the plugin's marketplace"},
		"another repository":        {strings.Replace(settings, "McReaper/rumblestrip-go\", \"ref", "octo/plugins\", \"ref", 1), `names no marketplace "rumblestrip-go" from McReaper/rumblestrip-go on GitHub, which the plugin comes from: run rumblestrip init, which pins it as the workflows`},
		"not JSON":                  {"{", "it isn't Claude Code's settings, as JSON (unexpected end of JSON input): delete it and run rumblestrip init, which writes it"},
		"the source laid out otherwise": {strings.Replace(settings, `{ "source": "github", "repo": "McReaper/rumblestrip-go", "ref": "`+commit+`" }`, `{ "source": "github", "repo": "McReaper/rumblestrip-go",
        "ref": "`+commit+`" }`, 1), "its marketplace entry isn't laid out as init writes it, so Renovate can't move the pin: run rumblestrip init, which writes it again"},
		"the attribution first": {attributionFirst(t, settings), "Renovate can't read the pin, which it reads only with the marketplaces before the attribution"},
	} {
		why := initrepo.PluginWhy([]byte(c.settings), initrepo.Version{Tag: "v0.2.0", Commit: commit})
		if (why == "") != (c.says == "") || !strings.Contains(why, c.says) {
			t.Errorf("%s: %q, want %q", name, why, c.says)
		}
	}
}

// WHY: the settings deny a force push to the default branch by its name,
// which init finds as git names origin's: trunk here, main by default.
func TestTheSettingsDenyAForcePushToTheDefaultBranchByItsName(t *testing.T) {
	for branch, want := range map[string]string{"trunk": "trunk", "": "main"} {
		fs, err := initrepo.Files(initrepo.Options{Version: initrepo.Version{Tag: "v0.2.0", Commit: commit}, Owner: "octo", OwnerEmail: "1+octo@users.noreply.github.com", UpdatesBot: "octo-updates[bot]", Branch: branch})
		if err != nil {
			t.Fatal(err)
		}
		var settings struct {
			Permissions struct {
				Deny []string `json:"deny"`
			} `json:"permissions"`
		}
		i := slices.IndexFunc(fs, func(f initrepo.File) bool { return f.Path == initrepo.SettingsFile })
		if err := json.Unmarshal(fs[i].Content, &settings); err != nil {
			t.Fatal(err)
		}
		for _, rule := range []string{"Bash(git push --force-with-lease * " + want + ")", "Bash(git push --force-with-lease * *:" + want + ")"} {
			if !slices.Contains(settings.Permissions.Deny, rule) {
				t.Errorf("default branch %q: the settings deny %q, want %s", branch, settings.Permissions.Deny, rule)
			}
		}
	}
	if _, err := initrepo.Files(initrepo.Options{Version: initrepo.Version{Tag: "v0.2.0", Commit: commit}, Owner: "octo", OwnerEmail: "1+octo@users.noreply.github.com", UpdatesBot: "octo-updates[bot]", Branch: `a")`}); err == nil {
		t.Error("a default branch that would end the deny rule wrote files")
	}
}

func TestTheFilesNeedTheOwnerTheUpdatesBotAndRumblestripsFullCommit(t *testing.T) {
	for _, o := range []initrepo.Options{
		{Version: initrepo.Version{Tag: "v0.2.0", Commit: commit}, UpdatesBot: "octo-updates[bot]"},
		{Version: initrepo.Version{Tag: "v0.2.0", Commit: "0123456"}, Owner: "octo", OwnerEmail: "1+octo@users.noreply.github.com", UpdatesBot: "octo-updates[bot]"},
		{Version: initrepo.Version{Tag: "v0.2.0", Commit: commit}, Owner: "octo", OwnerEmail: "1+octo@users.noreply.github.com"},
		{Version: initrepo.Version{Tag: "v0.2.0", Commit: commit}, Owner: "octo", OwnerEmail: "1+octo@users.noreply.github.com", UpdatesBot: "octo-updates[bot]\n    secrets: inherit"},
	} {
		if _, err := initrepo.Files(o); err == nil {
			t.Errorf("Files(%+v) wrote files", o)
		}
	}
}

// WHY: the repository names the App its agent acts as, so each clone acts
// as it; with no App known yet, init names none rather than a wrong one.
func TestTheFilesNameTheAppTheAgentActsAsWhenThereIsOne(t *testing.T) {
	if _, ok := files(t)[".rumblestrip/app.json"]; ok {
		t.Errorf("no App given, and Files names one")
	}
	fs, err := initrepo.Files(initrepo.Options{Version: initrepo.Version{Tag: "v0.2.0", Commit: commit}, Owner: "octo", OwnerEmail: "1+octo@users.noreply.github.com", UpdatesBot: "octo-updates[bot]", ClientID: "Iv23abc"})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fs {
		if f.Path == ".rumblestrip/app.json" {
			if want := "{\n  \"client_id\": \"Iv23abc\"\n}\n"; string(f.Content) != want {
				t.Errorf(".rumblestrip/app.json is\n%s\nwant\n%s", f.Content, want)
			}
			return
		}
	}
	t.Errorf("Files names no App: %v", fs)
}

func TestWriteKeepsAFileTheRepositoryHasAndWritesTheOthersOnce(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".github"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".github", "CODEOWNERS"), []byte("* @octo @hubot\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// WHY: Renovate replaces Dependabot; both would propose every update twice.
	if err := os.WriteFile(filepath.Join(dir, ".github", "dependabot.yml"), []byte("version: 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fs, err := initrepo.Files(initrepo.Options{Version: initrepo.Version{Tag: "v0.2.0", Commit: commit}, Owner: "octo", OwnerEmail: "1+octo@users.noreply.github.com", UpdatesBot: "octo-updates[bot]"})
	if err != nil {
		t.Fatal(err)
	}
	first, err := initrepo.Write(dir, fs)
	if err != nil {
		t.Fatal(err)
	}
	want := initrepo.Report{
		Written: []string{".github/workflows/rumblestrip.yml", ".github/workflows/rumblestrip-approval.yml", ".github/workflows/rumblestrip-renovate.yml", "renovate.json", ".claude/settings.json"},
		Kept:    []string{".github/CODEOWNERS"},
		Removed: []string{".github/dependabot.yml"},
	}
	if diff := cmp.Diff(want, first); diff != "" {
		t.Errorf("first run (-want +got):\n%s", diff)
	}
	if _, err := os.Stat(filepath.Join(dir, ".github", "dependabot.yml")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dependabot.yml is still there: %v", err)
	}
	again, err := initrepo.Write(dir, fs)
	if err != nil || len(again.Written) != 0 || len(again.Same) != 5 || len(again.Removed) != 0 {
		t.Errorf("second run: %+v, %v", again, err)
	}
}

var callers = []string{".github/workflows/rumblestrip.yml", ".github/workflows/rumblestrip-approval.yml", ".github/workflows/rumblestrip-renovate.yml"}

// WHY: the files that pin Rumblestrip: the callers, and the settings,
// which pin its plugin.
var pinned = []string{callers[0], callers[1], callers[2], initrepo.SettingsFile}

// WHY: a caller on another pin than the others fails the files gate, as
// do settings that pin the plugin elsewhere. Callers that differ by an
// older release's pin alone hold nothing of the owner's, so init moves
// them all, and the settings' pin, and writes a missing one. An edit in a
// caller, a pin it can't order, or one no older than its own leaves them
// all as they are, a missing one unwritten, and says which and why.
func TestWriteMovesTheCallersForwardAllOrNone(t *testing.T) {
	for _, c := range []struct {
		name, tag string
		change    func(t *testing.T, dir string)
		says      string // WHY: "" when init moves them all
	}{
		{"an older release", "v0.1.0", nil, ""},
		{"an older release, a caller missing", "v0.1.0", gone(callers[2]), ""},
		{"older releases, mixed", "v0.1.0", pinnedAt(callers[1], "v0.1.5"), ""},
		{"an older pre-release", "v0.2.0-rc.1", nil, ""},
		{"an older release, the settings missing", "v0.1.0", gone(initrepo.SettingsFile), ""},
		{"older releases, the settings' the oldest", "v0.1.0", pinnedAt(initrepo.SettingsFile, "v0.0.9"), ""},
		{"rumblestrip.yml edited, a caller missing", "v0.1.0", both(edited(callers[0]), gone(callers[2])), "rumblestrip.yml differs from what init writes beyond its pin"},
		{"the approval's caller edited", "v0.1.0", edited(callers[1]), "rumblestrip-approval.yml differs from what init writes beyond its pin"},
		{"older and newer, mixed", "v0.1.0", pinnedAt(callers[1], "v0.3.0"), "pins v0.3.0, no older than this init's v0.2.0"},
		{"a newer pre-release", "v0.3.0-rc.1", nil, "no older than this init's v0.2.0"},
		{"the settings at a newer release", "v0.1.0", pinnedAt(initrepo.SettingsFile, "v0.3.0"), ".claude/settings.json pins v0.3.0, newer than this init's v0.2.0"},
		{"the callers at a newer release, the settings missing", "v0.3.0", gone(initrepo.SettingsFile), "no older than this init's v0.2.0"},
		{"a commit no release names", "abababababab", nil, "pins a commit no release names"},
		{"a pin with no comment", "v0.1.0", uncommented, "pins a commit no release names"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := writtenAt(t, c.tag, c.change)
			before := pinnedIn(t, dir)
			got, err := initrepo.Write(dir, versionFiles(t, "v0.2.0", commit))
			if err != nil || !strings.Contains(got.HeldBy, c.says) || (c.says == "") != (got.HeldBy == "") {
				t.Fatalf("held by %q, %v, want %q", got.HeldBy, err, c.says)
			}
			// WHY: moved, every caller and the settings are what init
			// writes; held, each is as it was, a missing one still missing.
			want := before
			if c.says == "" {
				want = files(t)
			}
			checkPinned(t, pinnedIn(t, dir), want)
		})
	}
}

// WHY: the settings are the owner's too: init puts Rumblestrip's pin in
// them alone, keeping the owner's lines. It writes the marketplace entry
// whole, whatever its keys' order or repository, adds it where it's gone,
// and moves the release in the trailer, or adds the trailer back. Settings
// that aren't JSON it keeps as they are, for the files gate to say so.
func TestWriteMovesThePluginsPinAloneInTheOwnersSettings(t *testing.T) {
	const oldRef = `{ "source": "github", "repo": "McReaper/rumblestrip-go", "ref": "abababababababababababababababababababab" }`
	cut := func(from, to string) func(string) string {
		return func(s string) string { return strings.Replace(s, from, to, 1) }
	}
	same := func(s string) string { return s }
	written := files(t)[initrepo.SettingsFile]
	for _, c := range []struct {
		name       string
		edit, want func(string) string
	}{
		{"a deny rule of the owner's", cut(`"deny": [`, `"deny": ["Bash(rm -rf *)",`), cut(`"deny": [`, `"deny": ["Bash(rm -rf *)",`)},
		{"an older init's, which pinned nothing", func(s string) string {
			return cut(`, "ref": "`+strings.Repeat("ab", 20)+`"`, "")(cut("Rumblestrip v0.1.0 <", "Rumblestrip <")(s))
		}, same},
		{"another repository", cut("McReaper/rumblestrip-go\", \"ref", "octo/plugins\", \"ref"), same},
		{"the source's keys reordered", cut(oldRef, `{"ref":"`+strings.Repeat("ab", 20)+`","repo":"McReaper/rumblestrip-go","source":"github"}`), same},
		{"the source at the pin, in another order", cut(oldRef, `{"repo":"McReaper/rumblestrip-go","ref":"`+commit+`","source":"github"}`), same},
		{"the trailer gone", cut(`\nBuilt-with: Rumblestrip v0.1.0 <https://github.com/McReaper/rumblestrip-go>`, ""), same},
		{"the marketplace gone", cut(`"rumblestrip-go": {`, `"elsewhere": {`), nil},
		{"compact", func(s string) string { return compact(t, s) }, nil},
		{"not JSON", func(s string) string { return s + "}" }, nil},
	} {
		r, before, after := settingsMoved(t, c.edit)
		pinned := initrepo.PluginWhy([]byte(after), initrepo.Version{Tag: "v0.2.0", Commit: commit}) == ""
		moved := slices.Contains(r.Repinned, initrepo.SettingsFile)
		if c.want != nil && after != c.want(written) || moved != pinned || !moved && after != before {
			t.Errorf("%s: %+v, pinned %t, settings\n%s", c.name, r, pinned, after)
		}
	}
}

// WHY: the settings with their attribution moved before the marketplaces.
func attributionFirst(t *testing.T, settings string) string {
	t.Helper()
	start, end := strings.Index(settings, `  "attribution": {`), strings.Index(settings, `  "permissions"`)
	if start < 0 || end < start {
		t.Fatalf("no attribution in\n%s", settings)
	}
	attribution := settings[start:end]
	rest := settings[:start] + settings[end:]
	return strings.Replace(rest, `  "extraKnownMarketplaces"`, attribution+`  "extraKnownMarketplaces"`, 1)
}

func compact(t *testing.T, s string) string {
	t.Helper()
	var b bytes.Buffer
	if err := json.Compact(&b, []byte(s)); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// WHY: an app's renovate.json from an older init lacks the manager that
// moves the settings' pin: init adds it, enabled and grouped with the
// workflows' pins, and keeps the owner's own rules. An older manager of the
// settings it replaces. A config that groups none of the workflows' pins
// it keeps as it is, and says to write it again.
func TestWriteGivesRenovateWhatMovesTheSettingsPin(t *testing.T) {
	current := files(t)[initrepo.RenovateFile]
	older := regexp.MustCompile(`,\n\s+"custom\.regex"`).ReplaceAllString(current, "")
	older = older[:strings.Index(older, ",\n  \"customManagers\"")] + "\n}\n"
	if why := initrepo.RenovateWhy([]byte(current + "}")); !strings.Contains(why, "it isn't JSON as init writes it") {
		t.Errorf("init's renovate.json with a } more: %q", why)
	}
	if initrepo.RenovateWhy([]byte(current)) != "" || !strings.Contains(initrepo.RenovateWhy([]byte(older)), "run rumblestrip init, which adds what moves it") {
		t.Fatalf("RenovateWhy: init's %q, an older init's %q", initrepo.RenovateWhy([]byte(current)), initrepo.RenovateWhy([]byte(older)))
	}
	for _, c := range []struct {
		name, config, want string
	}{
		{"an older init's", older, current},
		{"an owner's rule more", strings.Replace(older, `"packageRules": [`, `"packageRules": [{"matchPackageNames": ["x"], "enabled": false},`, 1), ""},
		{"an older manager of the settings", strings.Replace(current, "[0-9a-f]{40}", "[0-9a-f]{7,40}", 1), current},
		{"compact", compact(t, older), ""},
		{"no group for the workflows' pins", strings.Replace(older, `"groupName": "Rumblestrip and the actions"`, `"automerge": false`, 1), "it groups no pins of the workflows"},
	} {
		r, after := renovateMoved(t, c.config)
		updated := slices.Contains(r.Updated, initrepo.RenovateFile)
		why := initrepo.RenovateWhy([]byte(after))
		if updated != (why == "") || !updated && (after != c.config || !strings.Contains(why, c.want)) || updated && c.want != "" && after != c.want {
			t.Errorf("%s: %+v, %q\n%s", c.name, r, why, after)
		}
	}
}

// WHY: renovate.json as config has it, after this init's Write.
func renovateMoved(t *testing.T, config string) (initrepo.Report, string) {
	t.Helper()
	dir := writtenAt(t, "v0.1.0", func(t *testing.T, dir string) {
		t.Helper()
		writeIn(t, filepath.Join(dir, initrepo.RenovateFile), config)
	})
	r, err := initrepo.Write(dir, versionFiles(t, "v0.2.0", commit))
	if err != nil {
		t.Fatal(err)
	}
	return r, string(readIn(t, dir, initrepo.RenovateFile))
}

// WHY: settings an older init wrote, then edited, before and after this
// init's Write.
func settingsMoved(t *testing.T, edit func(string) string) (r initrepo.Report, before, after string) {
	t.Helper()
	dir := writtenAt(t, "v0.1.0", func(t *testing.T, dir string) {
		t.Helper()
		writeIn(t, filepath.Join(dir, initrepo.SettingsFile), edit(string(readIn(t, dir, initrepo.SettingsFile))))
	})
	before = string(readIn(t, dir, initrepo.SettingsFile))
	r, err := initrepo.Write(dir, versionFiles(t, "v0.2.0", commit))
	if err != nil {
		t.Fatal(err)
	}
	return r, before, string(readIn(t, dir, initrepo.SettingsFile))
}

func checkPinned(t *testing.T, got, want map[string]string) {
	t.Helper()
	for _, p := range pinned {
		if got[p] != want[p] {
			t.Errorf("%s is\n%s\nwant\n%s", p, got[p], want[p])
		}
	}
}

func pinnedIn(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, p := range pinned {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		out[p] = string(data)
	}
	return out
}

func gone(p string) func(*testing.T, string) {
	return func(t *testing.T, dir string) {
		t.Helper()
		if err := os.Remove(filepath.Join(dir, filepath.FromSlash(p))); err != nil {
			t.Fatal(err)
		}
	}
}

func edited(p string) func(*testing.T, string) {
	return func(t *testing.T, dir string) {
		t.Helper()
		writeIn(t, filepath.Join(dir, p), string(readIn(t, dir, p))+"# the owner's line\n")
	}
}

func pinnedAt(p, tag string) func(*testing.T, string) {
	return func(t *testing.T, dir string) {
		t.Helper()
		for _, f := range versionFiles(t, tag, strings.Repeat("cd", 20)) {
			if f.Path == p {
				writeIn(t, filepath.Join(dir, p), string(f.Content))
			}
		}
	}
}

func uncommented(t *testing.T, dir string) {
	t.Helper()
	for _, p := range callers {
		writeIn(t, filepath.Join(dir, p), strings.ReplaceAll(string(readIn(t, dir, p)), " # v0.1.0", ""))
	}
}

func both(a, b func(*testing.T, string)) func(*testing.T, string) {
	return func(t *testing.T, dir string) {
		t.Helper()
		a(t, dir)
		b(t, dir)
	}
}

func writeIn(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func versionFiles(t *testing.T, tag, at string) []initrepo.File {
	t.Helper()
	fs, err := initrepo.Files(initrepo.Options{Version: initrepo.Version{Tag: tag, Commit: at}, Owner: "octo", OwnerEmail: "1+octo@users.noreply.github.com", UpdatesBot: "octo-updates[bot]"})
	if err != nil {
		t.Fatal(err)
	}
	return fs
}

// WHY: a repository init set up at tag, then changed.
func writtenAt(t *testing.T, tag string, change func(*testing.T, string)) string {
	t.Helper()
	dir := t.TempDir()
	if _, err := initrepo.Write(dir, versionFiles(t, tag, strings.Repeat("ab", 20))); err != nil {
		t.Fatal(err)
	}
	if change != nil {
		change(t, dir)
	}
	return dir
}

func readIn(t *testing.T, dir, p string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

type fakeAPI struct {
	calls  []string
	reply  map[string]string
	refuse string // WHY: GitHub refuses a setting a repository can't have, push protection on a private one
	gone   bool   // WHY: a secret init deletes may be gone already
}

func (f *fakeAPI) Call(_ context.Context, r initrepo.Request) ([]byte, error) {
	f.calls = append(f.calls, r.Method+" "+r.Path)
	body := string(r.Body)
	switch {
	case f.gone && r.Method == "DELETE":
		return nil, &ghapi.HTTPError{Status: 404, Message: "HTTP 404: Not Found"}
	case f.refuse != "" && strings.Contains(body, f.refuse):
		return nil, errors.New("HTTP 422: Secret scanning is not available for this repository")
	case r.Method != "PATCH":
	case strings.Contains(body, "security_and_analysis"):
		if !strings.Contains(body, `"secret_scanning_push_protection": {"status": "enabled"}`) {
			return nil, errors.New("push protection not asked")
		}
	case !strings.Contains(body, `"delete_branch_on_merge": true`):
		return nil, errors.New("the deletion of merged branches not asked")
	case !strings.Contains(body, `"allow_update_branch": true`):
		return nil, errors.New("the Update branch button not asked")
	}
	return []byte(f.reply[r.Method+" "+r.Path]), nil
}

func TestProtectBringsAnExistingRulesetToRumblestripsAndCreatesTheOther(t *testing.T) {
	var tags struct {
		Name string `json:"name"`
	}
	data, err := os.ReadFile("files/ruleset-tags.json")
	if err != nil || json.Unmarshal(data, &tags) != nil {
		t.Fatalf("the tag ruleset: %v", err)
	}
	api := &fakeAPI{reply: map[string]string{"GET repos/o/r/rulesets": `[{"id": 7, "name": "` + tags.Name + `"}]`}}
	if _, err := initrepo.Protect(t.Context(), api, "o/r"); err != nil {
		t.Fatal(err)
	}
	want := []string{"GET repos/o/r/rulesets", "POST repos/o/r/rulesets", "PUT repos/o/r/rulesets/7", "PATCH repos/o/r", "PATCH repos/o/r", "PUT repos/o/r/immutable-releases"}
	if diff := cmp.Diff(want, api.calls); diff != "" {
		t.Errorf("calls (-want +got):\n%s", diff)
	}
}

// WHY: GitHub refuses a push that holds a secret only on a public
// repository or one with Secret Protection: elsewhere init says so and
// sets the rest, since gitleaks still holds.
func TestProtectTurnsOnPushProtectionOrSaysWhyNot(t *testing.T) {
	for refuse, want := range map[string]string{
		"":                      "pushes holding a known secret refused",
		"security_and_analysis": "pushes holding a secret not refused by GitHub, which a private repository needs GitHub Secret Protection for: gitleaks still holds (HTTP 422: Secret scanning is not available for this repository)",
	} {
		api := &fakeAPI{reply: map[string]string{"GET repos/o/r/rulesets": `[]`}, refuse: refuse}
		lines, err := initrepo.Protect(t.Context(), api, "o/r")
		if err != nil || !slices.Contains(lines, want) || api.calls[len(api.calls)-1] != "PUT repos/o/r/immutable-releases" {
			t.Errorf("refusing %q: %q, %v after %v, want %q and the releases made immutable", refuse, lines, err, api.calls, want)
		}
	}
}

// WHY: GitHub's rules hold a direct push to the default branch: init sets
// them only once Rumblestrip's workflow is there, so it must tell the two.
func TestPushedTellsWhetherTheDefaultBranchHoldsRumblestripsWorkflow(t *testing.T) {
	const call = "GET repos/o/r/commits?path=.github/workflows/rumblestrip.yml&per_page=1"
	for reply, want := range map[string]bool{`[]`: false, `[{"sha": "abc"}]`: true} {
		api := &fakeAPI{reply: map[string]string{call: reply}}
		got, err := initrepo.Pushed(t.Context(), api, "o/r")
		if err != nil || got != want || !slices.Equal(api.calls, []string{call}) {
			t.Errorf("commits %s: Pushed = %v, %v after %v, want %v", reply, got, err, api.calls, want)
		}
	}
}

type fakeOwner struct {
	fakeAPI
	secrets []initrepo.Secret
}

func (f *fakeOwner) SetSecret(_ context.Context, s initrepo.Secret) error {
	f.secrets = append(f.secrets, s)
	return nil
}

// WHY: init once copied these secrets for Dependabot too; Renovate's
// pull requests read Actions' alone, so the copies go, if any.
func TestGiveAppStoresTheAppsClientIDAndKeyForActionsAlone(t *testing.T) {
	for _, gone := range []bool{false, true} {
		owner := &fakeOwner{fakeAPI: fakeAPI{gone: gone}}
		app := initrepo.InstalledApp{Repo: "o/r", ClientID: "Iv1", Key: []byte("the key")}
		app.Installation.Permissions = map[string]string{"contents": "write", "pull_requests": "write", "metadata": "read"}
		if _, err := initrepo.GiveApp(t.Context(), owner, app); err != nil {
			t.Fatalf("Dependabot's copies gone already %t: %v", gone, err)
		}
		want := []initrepo.Secret{
			{Repo: "o/r", Name: "RUMBLESTRIP_APP_CLIENT_ID", For: "actions", Value: []byte("Iv1")},
			{Repo: "o/r", Name: "RUMBLESTRIP_APP_KEY", For: "actions", Value: []byte("the key")},
		}
		if diff := cmp.Diff(want, owner.secrets); diff != "" {
			t.Errorf("secrets (-want +got):\n%s", diff)
		}
		deleted := []string{"DELETE repos/o/r/dependabot/secrets/RUMBLESTRIP_APP_CLIENT_ID", "DELETE repos/o/r/dependabot/secrets/RUMBLESTRIP_APP_KEY"}
		if diff := cmp.Diff(deleted, owner.calls); diff != "" {
			t.Errorf("Dependabot's copies (-want +got):\n%s", diff)
		}
	}
}

func TestGiveAppRefusesAnAppThatMayNotMergeAndSetsNoSecret(t *testing.T) {
	for _, c := range []struct {
		name  string
		perms map[string]string
		says  string
	}{
		{"reads the contents", map[string]string{"contents": "read", "pull_requests": "write"}, "may not write contents on o/r"},
		{"no pull requests", map[string]string{"contents": "write"}, "may not write pull_requests on o/r"},
	} {
		t.Run(c.name, func(t *testing.T) {
			owner := &fakeOwner{}
			app := initrepo.InstalledApp{Repo: "o/r", ClientID: "Iv1", Key: []byte("the key")}
			app.Installation.Permissions = c.perms
			_, err := initrepo.GiveApp(t.Context(), owner, app)
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("err = %v, want one saying %q", err, c.says)
			}
			if len(owner.secrets) != 0 {
				t.Errorf("secrets set: %d, want none", len(owner.secrets))
			}
		})
	}
}

// WHY: Renovate's token asks for each permission rumblestrip-renovate.yml
// names, and GitHub refuses it at night if the installation lacks one;
// init says so at once, and sets nothing.
func TestGiveUpdatesAppStoresItsSecretsOnlyWhenItHasWhatRenovateAsks(t *testing.T) {
	asked := renovatePermissions(t)
	owner := &fakeOwner{}
	app := initrepo.InstalledApp{Repo: "o/r", ClientID: "Iv9", Key: []byte("its key"), Installation: ghapp.Installation{Permissions: map[string]string{"metadata": "read"}}}
	maps.Copy(app.Installation.Permissions, asked)
	app.Installation.Permissions["administration"] = "write"
	if _, err := initrepo.GiveUpdatesApp(t.Context(), owner, app); err != nil {
		t.Fatal(err)
	}
	want := []initrepo.Secret{
		{Repo: "o/r", Name: "RENOVATE_APP_CLIENT_ID", For: "actions", Value: []byte("Iv9")},
		{Repo: "o/r", Name: "RENOVATE_APP_KEY", For: "actions", Value: []byte("its key")},
	}
	if diff := cmp.Diff(want, owner.secrets); diff != "" {
		t.Errorf("secrets (-want +got):\n%s", diff)
	}
	for p, level := range asked {
		owner := &fakeOwner{}
		less := map[string]string{p: map[string]string{"write": "read", "read": ""}[level]}
		for q, has := range app.Installation.Permissions {
			if q != p {
				less[q] = has
			}
		}
		lacking := app
		lacking.Installation.Permissions = less
		_, err := initrepo.GiveUpdatesApp(t.Context(), owner, lacking)
		if err == nil || !strings.Contains(err.Error(), "the updates App may not "+level+" "+p+" on o/r") || len(owner.secrets) != 0 {
			t.Errorf("an updates App that may not %s %s: %v, secrets %v", level, p, err, owner.secrets)
		}
	}
}

// WHY: the permissions rumblestrip-renovate.yml asks the updates App's
// token for, as GitHub's API names them.
func renovatePermissions(t *testing.T) map[string]string {
	t.Helper()
	data, err := os.ReadFile("../../.github/workflows/rumblestrip-renovate.yml")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^\s+permission-([a-z-]+): (read|write)$`).FindAllStringSubmatch(string(data), -1) {
		out[strings.ReplaceAll(m[1], "-", "_")] = m[2]
	}
	if len(out) == 0 {
		t.Fatal("rumblestrip-renovate.yml asks for no permission")
	}
	return out
}

func TestTheAppsManifestAsksNoWorkflowsAndNoAdministration(t *testing.T) {
	m, err := initrepo.Manifest("notes-agent", "http://127.0.0.1:9/created")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Permissions map[string]string `json:"default_permissions"`
		Redirect    string            `json:"redirect_url"`
	}
	if err := json.Unmarshal(m, &got); err != nil {
		t.Fatal(err)
	}
	_, workflows := got.Permissions["workflows"]
	_, admin := got.Permissions["administration"]
	if workflows || admin || got.Permissions["contents"] != "write" || got.Redirect != "http://127.0.0.1:9/created" {
		t.Errorf("manifest: %s", m)
	}
}

func TestTheFormPostsTheManifestToGitHubsNewAppPage(t *testing.T) {
	var b strings.Builder
	if err := initrepo.Form(&b, initrepo.NewAppURL("acme"), []byte(`{"name":"a<b"}`)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`action="https://github.com/organizations/acme/settings/apps/new"`, `value="{&#34;name&#34;:&#34;a&lt;b&#34;}"`} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("the form lacks %s:\n%s", want, b.String())
		}
	}
}

func TestExchangeTradesTheCodeForTheAppAndItsKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/app-manifests/abc/conversions" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusCreated)
		if _, err := w.Write([]byte(`{"id": 42, "slug": "notes-agent", "client_id": "Iv1", "pem": "KEY"}`)); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	ex := initrepo.Exchanger{Client: srv.Client(), BaseURL: srv.URL}
	app, err := ex.Exchange(t.Context(), "abc")
	if err != nil || app != (initrepo.App{ID: 42, Slug: "notes-agent", ClientID: "Iv1", PEM: "KEY"}) {
		t.Errorf("Exchange = %+v, %v", app, err)
	}
	if _, err := ex.Exchange(t.Context(), "expired"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("an expired code: %v", err)
	}
}

func TestTheWorkflowsForAPinAreTheOnesInitWritesForIt(t *testing.T) {
	all := files(t)
	written := []byte(all[".github/workflows/rumblestrip.yml"])
	got, err := initrepo.WorkflowsFor(written)
	if err != nil || len(got) != 3 {
		t.Fatalf("WorkflowsFor(what rumblestrip init wrote) = %v, %v", got, err)
	}
	for _, f := range got {
		if string(f.Content) != all[f.Path] {
			t.Errorf("WorkflowsFor's %s is not what rumblestrip init wrote:\n%s", f.Path, f.Content)
		}
	}
	if _, err := initrepo.WorkflowsFor([]byte("name: rumblestrip\n")); err == nil {
		t.Error("a rumblestrip.yml with no pin passes")
	}
	ownerless := []byte(strings.Replace(string(written), "      owner: octo\n", "", 1))
	if _, err := initrepo.WorkflowsFor(ownerless); err == nil {
		t.Error("a rumblestrip.yml naming no owner passes")
	}
	botless := []byte(strings.Replace(string(written), "      updates-bot: octo-updates[bot]\n", "", 1))
	if _, err := initrepo.WorkflowsFor(botless); err == nil || !strings.Contains(err.Error(), "run rumblestrip init") {
		t.Errorf("a rumblestrip.yml naming no updates bot: %v", err)
	}
}
