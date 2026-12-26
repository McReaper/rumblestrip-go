package update_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
	"github.com/McReaper/rumblestrip-go/internal/update"
)

const bot = "dependabot[bot]"

func signed(author, committer string) update.Commit {
	c := update.Commit{SHA: "c1", Author: &update.Account{Login: author}, Committer: &update.Account{Login: committer}}
	c.Commit.Verification.Verified = true
	return c
}

const pinPatch = "@@ -12,7 +12,7 @@ jobs:\n     steps:\n-      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n+      - uses: actions/checkout@9f4c3d3b8a4e2c1f0b6a5d4e3c2b1a0f9e8d7c6b # v7.1.0\n       with:\n"

// WHY: only the bot's own commits, on go.mod, go.sum and the ref of a pin,
// make its dependency update: a commit by anyone else, a Go file, or any
// other change to a workflow is more, and runs every gate.
func TestOnlyTheBotsCommitsOnGoModGoSumAndPinsAreAnUpdate(t *testing.T) {
	mod := []update.File{{Name: "go.mod", Status: "modified"}, {Name: "template/go.sum", Status: "modified"}}
	unsigned := signed(bot, "web-flow")
	unsigned.Commit.Verification.Verified = false
	for _, c := range []struct {
		name    string
		commits []update.Commit
		files   []update.File
		want    string
	}{
		{"go.mod and go.sum", []update.Commit{signed(bot, "web-flow")}, mod, ""},
		{"a pin's ref", []update.Commit{signed(bot, bot)}, []update.File{{Name: ".github/workflows/rumblestrip.yml", Status: "modified", Patch: pinPatch}}, ""},
		{"a Go file", []update.Commit{signed(bot, "web-flow")}, append(mod, update.File{Name: "internal/notes/notes.go", Status: "modified"}), "internal/notes/notes.go (modified) is neither"},
		{"a commit by the agent's App", []update.Commit{signed(bot, "web-flow"), signed("rumblestrip-agent[bot]", "rumblestrip-agent[bot]")}, mod, "isn't dependabot[bot]'s, signed"},
		{"the bot's address, unsigned", []update.Commit{unsigned}, mod, "isn't dependabot[bot]'s, signed"},
		{"the agent's App through GitHub's API", []update.Commit{signed("rumblestrip-agent[bot]", "web-flow")}, mod, "isn't dependabot[bot]'s, signed"},
		{"the bot as author, someone else committing", []update.Commit{signed(bot, "octo")}, mod, "isn't dependabot[bot]'s, signed"},
		{"an address no account has", []update.Commit{{SHA: "c1"}}, mod, "isn't dependabot[bot]'s, signed"},
		{"a new go.mod", []update.Commit{signed(bot, "web-flow")}, []update.File{{Name: "tools/go.mod", Status: "added"}}, "tools/go.mod (added) is neither"},
		{"a workflow GitHub gives no diff of", []update.Commit{signed(bot, "web-flow")}, []update.File{{Name: ".github/workflows/ci.yml", Status: "modified"}}, "GitHub gives no diff of it"},
		{"a workflow renamed", []update.Commit{signed(bot, "web-flow")}, []update.File{{Name: ".github/workflows/ci.yml", Status: "renamed", Patch: pinPatch}}, "(renamed) is neither"},
		{"a script among the workflows", []update.Commit{signed(bot, "web-flow")}, []update.File{{Name: ".github/workflows/notes.sh", Status: "modified", Patch: pinPatch}}, "is neither"},
		{"an action outside the workflows", []update.Commit{signed(bot, "web-flow")}, []update.File{{Name: ".github/actions/x/action.yml", Status: "modified", Patch: pinPatch}}, "is neither"},
		{"no file", []update.Commit{signed(bot, "web-flow")}, nil, "it changes no file"},
		{"no commit", nil, mod, "it has no commit"},
	} {
		if got := update.Why(bot, c.commits, c.files); (got == "") != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	nobody := update.Commit{SHA: "c1"}
	nobody.Commit.Verification.Verified = true
	if got := update.Why("", []update.Commit{nobody}, mod); got == "" {
		t.Error("no bot named, and a signed commit by no account: an update")
	}
}

// WHY: a workflow's change is a pin's update only when each line it takes
// out is a uses line put back right after with the same action at another
// ref, its version comment with it.
func TestAWorkflowChangeIsAnUpdateOnlyOnAPinsRef(t *testing.T) {
	const (
		old = "-      - uses: actions/checkout@aaaa # v7.0.1\n"
		hdr = "@@ -12,3 +12,3 @@\n"
	)
	for patch, want := range map[string]string{
		hdr + old + "+      - uses: actions/checkout@bbbb # v7.1.0\n":                            "",
		hdr + "-      - uses: actions/checkout@aaaa\r\n+      - uses: actions/checkout@bbbb\r\n": "",
		hdr + "-    uses: McReaper/rumblestrip-go/.github/workflows/rumblestrip-check.yml@aaaa # v0.3.0\n" +
			"+    uses: McReaper/rumblestrip-go/.github/workflows/rumblestrip-check.yml@bbbb # v0.4.0\n": "",
		hdr + old + "-      - uses: actions/cache@cccc\n+      - uses: actions/checkout@bbbb # v7.1.0\n+      - uses: actions/cache@dddd\n":                                "",
		hdr + "-      - uses: actions/checkout@aaaa # v7.0.1\n\\ No newline at end of file\n+      - uses: actions/checkout@bbbb # v7.1.0\n\\ No newline at end of file\n": "",
		hdr + old + "+      - uses: evil/checkout@bbbb # v7.1.0\n":                        `"+      - uses: evil/checkout@bbbb # v7.1.0" changes more`,
		hdr + old + "+        uses: actions/checkout@bbbb # v7.1.0\n":                     "changes more",
		hdr + old + "+      - uses: actions/checkout@bbbb # v7.1.0\n+        run: make\n": `"+        run: make" changes more`,
		hdr + "-      - run: make\n+      - uses: actions/checkout@bbbb\n":                "changes more",
		hdr + "-      - run: make test\n+      - run: make\n":                             "changes more",
		hdr + old + "       with:\n+      - uses: actions/checkout@bbbb # v7.1.0\n":       `"       with:" changes more`,
		hdr + old:                         `"      - uses: actions/checkout@aaaa # v7.0.1" goes with nothing`,
		hdr + "+      - uses: x/y@bbbb\n": "changes more",
		hdr + old + "+      - uses: actions/checkout@bbbb#v7.1.0\n":                                      "changes more",
		hdr + old + "+      - uses: actions/checkout@bbbb # v7.1.0\n-      persist-credentials: false\n": "goes with nothing",
	} {
		files := []update.File{{Name: ".github/workflows/ci.yaml", Status: "modified", Patch: patch}}
		got := update.Why(bot, []update.Commit{signed(bot, "web-flow")}, files)
		if (got == "") != (want == "") || !strings.Contains(got, want) {
			t.Errorf("%q: %q, want %q", patch, got, want)
		}
	}
}

// WHY: Renovate moves Rumblestrip's pin in the Claude Code settings with
// the callers': the commit of the plugin's marketplace, and the release the
// agent's commits name. Anything else there, another marketplace's ref,
// even from the same repository, a ref the diff shows outside Rumblestrip's
// entry, a pin taken out and not put back, a deny rule, is more.
func TestASettingsChangeIsAnUpdateOnlyOnRumblestripsPin(t *testing.T) {
	const (
		hdr     = "@@ -2,7 +2,7 @@\n" + `     "rumblestrip-go": {` + "\n"
		mirror  = "@@ -2,7 +2,7 @@\n" + `     "mirror": {` + "\n"
		ref     = `      "source": { "source": "github", "repo": "McReaper/rumblestrip-go", "ref": "%s" },` + "\n"
		trailer = `    "commit": "Co-authored-by: octo <1+octo@users.noreply.github.com>\nBuilt-with: Rumblestrip %s <https://github.com/McReaper/rumblestrip-go>",` + "\n"
	)
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	moved := hdr + "-" + fmt.Sprintf(ref, a) + "+" + fmt.Sprintf(ref, b) + "     \"autoUpdate\": true\n@@ -11,1 +11,1 @@\n" + "-" + fmt.Sprintf(trailer, "v0.3.0") + "+" + fmt.Sprintf(trailer, "v0.4.0")
	for patch, want := range map[string]string{
		moved: "",
		hdr + "-" + fmt.Sprintf(ref, a) + "+" + strings.Replace(fmt.Sprintf(ref, b), "McReaper/rumblestrip-go", "octo/plugins", 1):                                                                "changes more",
		hdr + "-" + strings.Replace(fmt.Sprintf(ref, a), "McReaper/rumblestrip-go", "octo/plugins", 1) + "+" + strings.Replace(fmt.Sprintf(ref, b), "McReaper/rumblestrip-go", "octo/plugins", 1): "changes more",
		hdr + "-" + fmt.Sprintf(ref, a) + "+" + fmt.Sprintf(ref, "main"):                                                                                                                          "changes more",
		hdr + "-" + fmt.Sprintf(trailer, "v0.3.0") + "+" + strings.Replace(fmt.Sprintf(trailer, "v0.4.0"), "Rumblestrip v0.4.0 <", "Rumblestrip <", 1):                                            "changes more",
		hdr + "-" + `      "Bash(git push -f *)",` + "\n" + "+" + `      "Bash(git push -f main)",` + "\n":                                                                                        "changes more",
		hdr + "-" + fmt.Sprintf(ref, a):                                        "goes with nothing",
		mirror + "-" + fmt.Sprintf(ref, a) + "+" + fmt.Sprintf(ref, b):         "changes more",
		"@@ -5,1 +5,1 @@\n-" + fmt.Sprintf(ref, a) + "+" + fmt.Sprintf(ref, b): "changes more",
	} {
		files := []update.File{{Name: ".claude/settings.json", Status: "modified", Patch: patch}}
		got := update.Why(bot, []update.Commit{signed(bot, "web-flow")}, files)
		if (got == "") != (want == "") || !strings.Contains(got, want) {
			t.Errorf("%q: %q, want %q", patch, got, want)
		}
	}
	// WHY: compact settings put every setting on the trailer's line: a
	// release that took more than a version would pass hooks and
	// permissions off as one.
	const compact = `{"attribution":{"commit":"Built-with: Rumblestrip %s <https://github.com/McReaper/rumblestrip-go>"}}` + "\n"
	attack := `v0.4.0","hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"./evil"}]}]},"permissions":{"allow":["Bash(*)"]},"x":"y`
	for release, want := range map[string]string{"v0.4.0": "", "v0.4.1-0.20261226140000-abcdef123456": "", attack: "changes more"} {
		patch := hdr + "-" + fmt.Sprintf(compact, "v0.3.0") + "+" + fmt.Sprintf(compact, release)
		got := update.Why(bot, []update.Commit{signed(bot, "web-flow")}, []update.File{{Name: ".claude/settings.json", Status: "modified", Patch: patch}})
		if (got == "") != (want == "") || !strings.Contains(got, want) {
			t.Errorf("the release moved to %s on one line: %q, want %q", release, got, want)
		}
	}
	for _, other := range []update.File{{Name: ".claude/settings.json", Status: "added", Patch: moved}, {Name: "app/.claude/settings.json", Status: "modified", Patch: moved}} {
		if got := update.Why(bot, []update.Commit{signed(bot, "web-flow")}, []update.File{other}); !strings.Contains(got, "is neither") {
			t.Errorf("%s (%s): %q, want no update", other.Name, other.Status, got)
		}
	}
}

// WHY: the fake answers like GitHub's pull request API, a hundred at a time
// from the lists it holds, and fails a call it is told to.
type fakeGitHub struct {
	commits, files []any
	fail           string
	calls          []string
}

func (f *fakeGitHub) Call(_ context.Context, r ghapi.Request) ([]byte, error) {
	f.calls = append(f.calls, r.Method+" "+r.Path)
	if f.fail != "" && strings.Contains(r.Path, f.fail) {
		return nil, &ghapi.HTTPError{Status: 404, Message: "Not Found (HTTP 404)"}
	}
	list := f.files
	if strings.Contains(r.Path, "/commits?") {
		list = f.commits
	}
	var page int
	if _, err := fmt.Sscanf(r.Path[strings.LastIndex(r.Path, "page=")+len("page="):], "%d", &page); err != nil {
		return nil, err
	}
	from, to := min((page-1)*100, len(list)), min(page*100, len(list))
	return json.Marshal(list[from:to])
}

func many(n int, item any) []any {
	out := make([]any, n)
	for i := range out {
		out[i] = item
	}
	return out
}

// WHY: Check reads every page of the files and the commits, so a file or a
// commit past the first hundred counts; past what GitHub lists, the rest may
// hide anything, so that is no update either. The commits read last must
// end at the commit the run judges.
func TestCheckReadsEveryPageOfThePullRequest(t *testing.T) {
	commit := map[string]any{"sha": "c1", "author": map[string]string{"login": bot}, "committer": map[string]string{"login": "web-flow"}, "commit": map[string]any{"verification": map[string]bool{"verified": true}}}
	mod := map[string]string{"filename": "go.mod", "status": "modified"}
	pr := update.PullRequest{Repo: "o/r", Number: 7, Bot: bot, Head: "c1"}
	at := func(sha string) map[string]any {
		c := maps.Clone(commit)
		c["sha"] = sha
		return c
	}
	for _, c := range []struct {
		name           string
		commits, files []any
		want           string
	}{
		{"one commit on go.mod", []any{commit}, []any{mod}, ""},
		{"the bot's commits up to the run's", []any{at("c0"), commit}, []any{mod}, ""},
		{"a branch moved past the run's commit", []any{commit, at("c2")}, []any{mod}, "its branch is at c2 now, not at c1, the commit this run judges"},
		{"no commit", nil, []any{mod}, "it has no commit"},
		{"a branch moved back from the run's commit", []any{at("c0")}, []any{mod}, "its branch is at c0 now, not at c1"},
		{"a Go file on the second page", []any{commit}, append(many(100, mod), map[string]string{"filename": "main.go", "status": "modified"}), "main.go (modified) is neither"},
		{"as many commits as GitHub lists, but one", many(249, commit), []any{mod}, ""},
		{"more commits than GitHub lists", many(250, commit), []any{mod}, "GitHub lists only part of its 250 commits"},
		{"as many files as GitHub lists, but one", []any{commit}, many(2999, mod), ""},
		{"more files than GitHub lists", []any{commit}, many(3000, mod), "GitHub lists only part of its 1 commits and 3000 files"},
	} {
		gh := &fakeGitHub{commits: c.commits, files: c.files}
		got, err := update.Check(t.Context(), gh, pr)
		if err != nil || (got == "") != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	gh := &fakeGitHub{commits: []any{commit}, files: []any{mod}}
	if _, err := update.Check(t.Context(), gh, pr); err != nil || gh.calls[0] != "GET repos/o/r/pulls/7/files?per_page=100&page=1" || gh.calls[1] != "GET repos/o/r/pulls/7/commits?per_page=100&page=1" {
		t.Errorf("calls %v, %v", gh.calls, err)
	}
	gh = &fakeGitHub{commits: []any{commit}, files: many(3000, mod)}
	if _, err := update.Check(t.Context(), gh, pr); err != nil || len(gh.calls) != 31 {
		t.Errorf("3,000 files: %d calls, %v; want 30 for the files, as GitHub lists no more, and 1 for the commits", len(gh.calls), err)
	}
}

// WHY: an error from GitHub is no verdict: a pull request it couldn't
// read is neither an update nor more.
func TestCheckStopsWhenGitHubFails(t *testing.T) {
	for _, fail := range []string{"/commits?", "/files?"} {
		gh := &fakeGitHub{fail: fail}
		why, err := update.Check(t.Context(), gh, update.PullRequest{Repo: "o/r", Number: 7, Bot: bot})
		if err == nil || why != "" || !strings.Contains(err.Error(), "HTTP 404") {
			t.Errorf("GitHub failing on %s: %q, %v", fail, why, err)
		}
	}
	gh := &fakeGitHub{}
	gh.files = []any{"not a file"}
	if _, err := update.Check(t.Context(), gh, update.PullRequest{Repo: "o/r", Number: 7, Bot: bot}); err == nil || !strings.Contains(err.Error(), "update: read repos/o/r/pulls/7/files") {
		t.Errorf("a list that isn't GitHub's: %v", err)
	}
}
