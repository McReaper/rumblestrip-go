package proof_test

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/initrepo"
	"github.com/McReaper/rumblestrip-go/internal/pin"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapp"
	"github.com/McReaper/rumblestrip-go/internal/staledocs"
)

type ruleset struct {
	Target     string `json:"target"`
	Conditions struct {
		RefName struct {
			Include []string `json:"include"`
		} `json:"ref_name"`
	} `json:"conditions"`
	BypassActors []struct {
		ActorType  string `json:"actor_type"`
		BypassMode string `json:"bypass_mode"`
	} `json:"bypass_actors"`
	Rules []struct {
		Type       string          `json:"type"`
		Parameters json.RawMessage `json:"parameters"`
	} `json:"rules"`
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

// WHY: Rumblestrip isn't merged as an app (ADR 12). The agent acts as the
// owner's account, so a review it needs can't tell the two apart, and a
// bypass would skip the proofs too. A change merges through a pull request
// once ci.yml's job passes, and nobody may bypass that.
func TestRumblestripsRulesetMergesWhatCIPassedAndNoOneBypassesIt(t *testing.T) {
	var r ruleset
	readJSON(t, "../.github/ruleset.json", &r)
	if len(r.BypassActors) != 0 {
		t.Errorf("nobody may bypass Rumblestrip's ruleset: %+v", r.BypassActors)
	}
	rules := map[string]string{}
	for _, rule := range r.Rules {
		rules[rule.Type] = compactJSON(t, rule.Parameters)
	}
	want := map[string]string{
		"deletion": "", "non_fast_forward": "", "required_linear_history": "",
		"pull_request":           `{"required_approving_review_count":0,"dismiss_stale_reviews_on_push":false,"require_code_owner_review":false,"require_last_push_approval":false,"required_review_thread_resolution":false,"allowed_merge_methods":["squash"]}`,
		"required_status_checks": `{"strict_required_status_checks_policy":false,"do_not_enforce_on_create":false,"required_status_checks":[{"context":"rumblestrip","integration_id":15368}]}`,
	}
	if !maps.Equal(rules, want) {
		t.Errorf("Rumblestrip's ruleset:\n%v\nwant:\n%v", rules, want)
	}
	if !strings.Contains(readFile(t, "../.github/workflows/ci.yml"), "\n  rumblestrip:\n") {
		t.Error("ci.yml has no rumblestrip job, which the ruleset requires")
	}
}

// WHY: a pull request in a GitHub stack has the branch below as its base,
// and github.base_ref names the stack's base, main: a guard judging against
// it counted the whole stack below (#253: 789 lines, not its own 394).
// Every workflow reads the pull request's own base.
func TestEveryWorkflowJudgesAPullRequestAgainstItsOwnBase(t *testing.T) {
	files, err := filepath.Glob("../.github/workflows/*.yml")
	if err != nil || len(files) == 0 {
		t.Fatalf("the workflows: %v", err)
	}
	for _, f := range files {
		if strings.Contains(readFile(t, f), "github.base_ref") {
			t.Errorf("%s reads github.base_ref, the stack's base: read github.event.pull_request.base.ref", f)
		}
	}
	for _, step := range []string{"List what the change loosens, for the owner", "Judge Rumblestrip with the change's own Rumblestrip"} {
		if got, want := stepRun(t, ciWorkflow, step).env["BASE"], "${{ github.event.pull_request.base.ref }}"; got != want {
			t.Errorf("ci.yml's step %q takes BASE from %s, want %s", step, got, want)
		}
	}
}

func compactJSON(t *testing.T, data []byte) string {
	t.Helper()
	var b bytes.Buffer
	if len(data) == 0 {
		return ""
	}
	if err := json.Compact(&b, data); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// WHY: an app's change merges by itself once green. GitHub asks no review
// but the code owners' on the harness and keeps every approval on record;
// Rumblestrip's checks, which only GitHub Actions may report, holds the rest that
// is the owner's against the content they approved. No update rule, so
// Rumblestrip's merge job can land the change.
func TestTheAppsRulesetMergesAGreenChangeAndHoldsWhatIsTheOwners(t *testing.T) {
	var r ruleset
	readJSON(t, "../internal/initrepo/files/ruleset.json", &r)
	var types []string
	for _, rule := range r.Rules {
		types = append(types, rule.Type)
		var want []string
		switch rule.Type {
		case "pull_request":
			want = []string{`"required_approving_review_count": 0`, `"require_code_owner_review": true`, `"dismiss_stale_reviews_on_push": false`, `"require_last_push_approval": false`}
		case "required_status_checks":
			want = []string{`{ "context": "` + appCheck(t) + `", "integration_id": 15368 }`, `{ "context": "` + approvalStatus + `", "integration_id": 15368 }`}
		}
		for _, p := range want {
			if !strings.Contains(string(rule.Parameters), p) {
				t.Errorf("%s rule lacks %s", rule.Type, p)
			}
		}
	}
	if slices.Contains(types, "update") {
		t.Error("an update rule stops Rumblestrip's merge job")
	}
	for _, want := range []string{"pull_request", "required_status_checks", "non_fast_forward", "deletion"} {
		if !slices.Contains(types, want) {
			t.Errorf("the ruleset lacks a %s rule", want)
		}
	}
}

// WHY: a job of a called workflow reports its check as "<caller's job's
// name> / <its name>": a ruleset requiring the merge check's job by its
// own name waits for a check that never comes, and no change merges.
func appCheck(t *testing.T) string {
	t.Helper()
	var caller []string
	for _, body := range jobs(t, "../internal/initrepo/files/rumblestrip.yml") {
		if strings.Contains(body, "/rumblestrip-check.yml@") {
			caller = append(caller, jobName(t, body))
		}
	}
	check, ok := jobs(t, "../.github/workflows/rumblestrip-check.yml")["check"]
	if len(caller) != 1 || !ok {
		t.Fatalf("rumblestrip.yml calls the merge check from one job, its check job reports: %v", caller)
	}
	return caller[0] + " / " + jobName(t, check)
}

func jobName(t *testing.T, body string) string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^    name: (.+)$`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("a job has no name:\n%s", body)
	}
	return m[1]
}

// WHY: the ruleset requires the status by this context, and the review
// sheet's job posts it under the same one.
const approvalStatus = "Rumblestrip / Owner approval"

func jobs(t *testing.T, path string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_, body, ok := strings.Cut(string(data), "\njobs:\n")
	if !ok {
		t.Fatalf("%s has no jobs", path)
	}
	job := regexp.MustCompile(`^  ([a-z][a-z0-9_-]*):\s*$`)
	out := map[string]string{}
	id := ""
	for line := range strings.Lines(body) {
		if m := job.FindStringSubmatch(strings.TrimRight(line, "\n")); m != nil {
			id = m[1]
			out[id] = ""
		} else if id != "" {
			out[id] += line
		}
	}
	return out
}

// WHY: the merge check runs on pull requests only, so every check it
// reports counts for the ruleset; the owner's approval re-runs the review
// sheet's job of that run, from a workflow of its own, whose jobs never
// show as skipped on the pull request.
func TestTheOwnersApprovalReRunsTheMergeCheckFromAWorkflowOfItsOwn(t *testing.T) {
	for path, want := range map[string][]string{
		"../internal/initrepo/files/rumblestrip.yml":          {"/rumblestrip-check.yml@", "    name: Pull request\n"},
		"../internal/initrepo/files/rumblestrip-approval.yml": {"/rumblestrip-approval.yml@", "actions: write", "statuses: read"},
	} {
		js := jobs(t, path)
		if len(js) != 1 {
			t.Errorf("%s has jobs %v, want one", path, slices.Sorted(maps.Keys(js)))
		}
		for _, body := range js {
			for _, w := range want {
				if !strings.Contains(body, w) {
					t.Errorf("%s's job lacks %q:\n%s", path, w, body)
				}
			}
		}
	}
	for path, trigger := range map[string]string{"../internal/initrepo/files/rumblestrip.yml": "\n  pull_request:\n", "../internal/initrepo/files/rumblestrip-approval.yml": "\n  pull_request_review:\n"} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		on, _, _ := strings.Cut(string(data), "\njobs:\n")
		if strings.Count(on, "\n  pull_request") != 1 || !strings.Contains(on, trigger) {
			t.Errorf("%s runs on more or other than%s", path, trigger)
		}
	}
}

// WHY: an app's Renovate runs every night, from Rumblestrip's workflow at
// the commit rumblestrip.yml pins, as the owner's updates App: the caller
// grants nothing and passes that App's secrets alone, and the workflow has
// GitHub sign the bot's commits, the only ones the merge check takes as an
// update.
func TestTheAppsRenovateRunsEveryNightAsTheUpdatesApp(t *testing.T) {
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

// WHY: GitHub counts a skipped check as passed. An edit of the description
// alone runs nothing at all, by the caller's condition, rather than a run
// whose Check skips; and Check runs whatever the jobs before it did, so it
// fails rather than skips.
func TestTheRequiredCheckNeverSkips(t *testing.T) {
	pr := jobs(t, "../internal/initrepo/files/rumblestrip.yml")["pr"]
	if !strings.Contains(pr, "    if: github.event.action != 'edited' || github.event.changes.title || github.event.changes.base\n") {
		t.Errorf("rumblestrip.yml's job runs on every edit:\n%s", pr)
	}
	called := jobs(t, "../.github/workflows/rumblestrip-check.yml")
	if !strings.Contains(called["check"], "    if: ${{ !cancelled() }}\n") {
		t.Errorf("Check skips when a job before it failed:\n%s", called["check"])
	}
	for id, body := range called {
		if id != "check" && id != "merge" && strings.Contains(body, "\n    if:") {
			t.Errorf("rumblestrip-check.yml's %s job has a condition: a job it skips makes Check pass", id)
		}
	}
}

// WHY: the owner's approval status is required, and only a job that runs
// none of the change's code may post it: code under test could read the
// job's token. The review sheet's job alone writes statuses, through
// rumblestrip review --post, whose status the sheet's proof reads, and
// takes the MCP tools from the job that runs the programs with a read-only
// token.
func TestOnlyTheReviewSheetsJobPostsTheOwnersApproval(t *testing.T) {
	all := jobs(t, "../.github/workflows/rumblestrip-check.yml")
	for id, body := range all {
		writes := strings.Contains(body, "statuses: write")
		if writes != (id == "review") {
			t.Errorf("job %s writes statuses: %v", id, writes)
		}
	}
	review := all["review"]
	if !strings.Contains(review, "approval=$(rumblestrip review ") || !strings.Contains(review, " --post ") || strings.Contains(review, "go test") || strings.Contains(review, "rumblestrip check") ||
		!strings.Contains(review, `--tools "$RUNNER_TEMP/tools/tools.json" --post`) {
		t.Errorf("the review sheet's job doesn't post the owner's approval with rumblestrip review --post, runs the change's code, or reads the tools from no list:\n%s", review)
	}
	if tools := all["tools"]; !strings.Contains(tools, "    permissions:\n      contents: read\n    steps:") || !strings.Contains(tools, "--list-tools") {
		t.Errorf("the MCP tools job lists no tools, or with more than a read-only token:\n%s", tools)
	}
}

func TestTheTagRulesetLetsOnlyTheOwnerTagARelease(t *testing.T) {
	var r ruleset
	readJSON(t, "../internal/initrepo/files/ruleset-tags.json", &r)
	if r.Target != "tag" || !slices.Equal(r.Conditions.RefName.Include, []string{"~ALL"}) {
		t.Errorf("the ruleset must hold every tag: target %q, include %v", r.Target, r.Conditions.RefName.Include)
	}
	var types []string
	for _, rule := range r.Rules {
		types = append(types, rule.Type)
	}
	for _, want := range []string{"creation", "update", "deletion"} {
		if !slices.Contains(types, want) {
			t.Errorf("the tag ruleset lacks a %s rule", want)
		}
	}
	if len(r.BypassActors) != 1 || r.BypassActors[0].ActorType != "RepositoryRole" || r.BypassActors[0].BypassMode != "always" {
		t.Errorf("only the admin role may tag, from its own clone: %+v", r.BypassActors)
	}
}

type claudeSettings struct {
	Marketplaces   map[string]any  `json:"extraKnownMarketplaces"`
	EnabledPlugins map[string]bool `json:"enabledPlugins"`
	Permissions    struct {
		Deny []string `json:"deny"`
	} `json:"permissions"`
	Hooks map[string][]struct {
		Matcher string `json:"matcher"`
		Hooks   []struct {
			Command string `json:"command"`
		} `json:"hooks"`
	} `json:"hooks"`
}

func initFiles(t *testing.T) map[string]string {
	t.Helper()
	return initFilesAt(t, initrepo.Version{Tag: "v0.2.0", Commit: strings.Repeat("ab", 20)})
}

func initFilesAt(t *testing.T, v initrepo.Version) map[string]string {
	t.Helper()
	fs, err := initrepo.Files(initrepo.Options{Version: v, Owner: "OWNER", OwnerEmail: "1+OWNER@users.noreply.github.com", UpdatesBot: "owner-updates[bot]"})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range fs {
		out[f.Path] = string(f.Content)
	}
	return out
}

// WHY: deny rules a plugin can't carry; the repository's settings, written
// by rumblestrip init, hold them and turn Rumblestrip's plugin on, managed settings do
// both where the agent can't undo them, and the plugin's hooks refuse what
// a deny rule's text misses (git -C . push). Managed settings name no
// marketplace: theirs would replace the repository's, which pins the
// plugin where the workflows pin Rumblestrip. The session's end hook runs
// when Claude Code exits, not on /clear or /resume, which go on in the same
// process.
func TestTheAgentSettingsDenyBypassesAndThePluginRunsRumblestripsHooks(t *testing.T) {
	var project, managed, plugin claudeSettings
	if err := json.Unmarshal([]byte(initFiles(t)[".claude/settings.json"]), &project); err != nil {
		t.Fatal(err)
	}
	readJSON(t, "../docs/managed-settings.json", &managed)
	if managed.Marketplaces != nil {
		t.Errorf("the managed settings name a marketplace, which replaces the repository's pinned one: %v", managed.Marketplaces)
	}
	readJSON(t, "../plugin/hooks/hooks.json", &plugin)
	for _, want := range []string{"Bash(git commit --no-verify *)", "Bash(git push --force *)", "Bash(git push --force-with-lease * main)", "Bash(gh pr merge *)", "Edit(./.github/**)"} {
		if !slices.Contains(project.Permissions.Deny, want) {
			t.Errorf("deny lacks %s", want)
		}
	}
	// WHY: the agent rebases its own pull request while the owner hasn't
	// approved it; main's ruleset refuses any force push there anyway.
	if slices.Contains(project.Permissions.Deny, "Bash(git push --force-with-lease *)") {
		t.Error("deny refuses --force-with-lease on the agent's own branches")
	}
	if !slices.Equal(project.Permissions.Deny, managed.Permissions.Deny) || !project.EnabledPlugins["rumblestrip@rumblestrip-go"] || !managed.EnabledPlugins["rumblestrip@rumblestrip-go"] {
		t.Errorf("the repository's and the managed settings differ: %+v, %+v", project, managed)
	}
	for event, command := range map[string]string{"PreToolUse": "hook pre-tool", "PostToolUse": "hook post-edit", "SessionEnd": "hook session-end"} {
		groups := plugin.Hooks[event]
		if len(groups) == 0 || len(groups[0].Hooks) == 0 || !strings.Contains(groups[0].Hooks[0].Command, `"${CLAUDE_PLUGIN_ROOT}/bin/rumblestrip" `+command) {
			t.Errorf("the plugin's %s hook does not run rumblestrip %s: %+v", event, command, groups)
		}
	}
	if stop, ok := plugin.Hooks["Stop"]; ok {
		t.Errorf("the plugin has a Stop hook, which runs at each of the agent's replies; the work is checked before a push: %+v", stop)
	}
	if end := plugin.Hooks["SessionEnd"]; len(end) > 0 {
		matcher := regexp.MustCompile("^(" + end[0].Matcher + ")$")
		for reason, runs := range map[string]bool{"prompt_input_exit": true, "logout": true, "other": true, "clear": false, "resume": false} {
			if matcher.MatchString(reason) != runs {
				t.Errorf("the session's end hook, matching %q, runs on %s: %t", end[0].Matcher, reason, !runs)
			}
		}
	}
}

// WHY: the owner asks the agent to turn a gate off or back on, so the
// settings let it edit the gates file, and deny the other files Rumblestrip
// keeps in .rumblestrip/. The pre-tool hook refuses any other file there.
func TestTheAgentSettingsLetTheAgentEditTheGatesAndNoOtherRumblestripFile(t *testing.T) {
	var project claudeSettings
	if err := json.Unmarshal([]byte(initFiles(t)[".claude/settings.json"]), &project); err != nil {
		t.Fatal(err)
	}
	var denied []string
	for _, rule := range project.Permissions.Deny {
		if f, ok := strings.CutPrefix(rule, "Edit(./.rumblestrip/"); ok {
			denied = append(denied, ".rumblestrip/"+strings.TrimSuffix(f, ")"))
		}
	}
	if want := []string{ghapp.RepoFile, staledocs.File}; !slices.Equal(denied, want) {
		t.Errorf("the settings deny editing %q in .rumblestrip/, want %q and never %s", denied, want, guard.GatesFile)
	}
}

// WHY: the commit on the default branch is Rumblestrip's merge job's; the
// agent's own commits and pull requests name Rumblestrip, not Claude, without
// a prompt saying so, and the commits the release, as the merge job's do.
func TestTheSettingsNameRumblestripInTheAgentsCommitsAndPullRequests(t *testing.T) {
	var settings struct {
		Attribution struct {
			Commit     string `json:"commit"`
			PR         string `json:"pr"`
			SessionURL *bool  `json:"sessionUrl"`
		} `json:"attribution"`
	}
	if err := json.Unmarshal([]byte(initFiles(t)[".claude/settings.json"]), &settings); err != nil {
		t.Fatal(err)
	}
	a := settings.Attribution
	if a.Commit != "Co-authored-by: OWNER <1+OWNER@users.noreply.github.com>\nBuilt-with: Rumblestrip v0.2.0 <https://github.com/McReaper/rumblestrip-go>" ||
		!strings.HasSuffix(a.PR, "Built with [Rumblestrip](https://github.com/McReaper/rumblestrip-go)") ||
		a.SessionURL == nil || *a.SessionURL {
		t.Errorf("attribution = %+v", a)
	}
}

// WHY: plugin/bin/rumblestrip runs in a repository rumblestrip init set
// up, with a go on the PATH whose install writes a rumblestrip that says
// how it was called and what it read, and ends with FAKE_EXIT. Asked its
// protocol, that rumblestrip says FAKE_PROTOCOL, or fails, as a version
// from before the relay does, with FAKE_PROTOCOL=none; go fails with
// FAKE_GO_EXIT. Both log their calls.
type relay struct{ dir, fakes, cache, log, commit, input string }

const fakeGo = `#!/bin/sh
echo "go $*" >> "$FAKE_LOG"
[ "${FAKE_GO_EXIT:-0}" = 0 ] || exit "$FAKE_GO_EXIT"
cat > "$GOBIN/rumblestrip" <<'EOF'
#!/bin/sh
echo "rumblestrip $*" >> "$FAKE_LOG"
if [ "$1 $2" = "plugin protocol" ]; then
  [ "${FAKE_PROTOCOL:-1}" != none ] || exit 1
  echo "${FAKE_PROTOCOL:-1}"
  exit 0
fi
echo "rumblestrip $*"
in=$(cat)
[ -z "$in" ] || echo "stdin: $in"
exit "${FAKE_EXIT:-0}"
EOF
chmod +x "$GOBIN/rumblestrip"
`

func newRelay(t *testing.T) relay {
	t.Helper()
	tmp := t.TempDir()
	r := relay{dir: t.TempDir(), fakes: t.TempDir(), cache: filepath.Join(tmp, "cache"), log: filepath.Join(tmp, "calls.log"), commit: strings.Repeat("ab", 20)}
	fs, err := initrepo.Files(initrepo.Options{Version: initrepo.Version{Tag: "v0.3.0", Commit: r.commit}, Owner: "octo", OwnerEmail: "1+octo@users.noreply.github.com", UpdatesBot: "octo-updates[bot]"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := initrepo.Write(r.dir, fs); err != nil {
		t.Fatal(err)
	}
	gitIn(t, r.dir, "init", "-q")
	gitIn(t, r.dir, "add", "-A")
	gitIn(t, r.dir, "commit", "-q", "-m", "init")
	if err := os.WriteFile(filepath.Join(r.fakes, "go"), []byte(fakeGo), 0o600); err != nil {
		t.Fatal(err)
	}
	runIn(t, place{dir: r.fakes}, "chmod", "+x", "go")
	return r
}

type relayRun struct {
	code     int
	out, err string
}

// WHY: env sets the fakes: FAKE_EXIT, FAKE_PROTOCOL, FAKE_GO_EXIT.
func (r relay) run(t *testing.T, env string, args ...string) relayRun {
	t.Helper()
	path, err := filepath.Abs("../plugin/bin/rumblestrip")
	if err != nil {
		t.Fatal(err)
	}
	script := `PATH="$(cd "$1" && pwd):$PATH"; l=$2; shift 2; exec "$l" "$@"`
	cmd := exec.CommandContext(t.Context(), "sh", append([]string{"-c", script, "sh", filepath.ToSlash(r.fakes), filepath.ToSlash(path)}, args...)...)
	cmd.Dir = r.dir
	cmd.Stdin = strings.NewReader(r.input)
	cmd.Env = append(os.Environ(), "FAKE_LOG="+filepath.ToSlash(r.log), "XDG_CACHE_HOME="+filepath.ToSlash(r.cache))
	cmd.Env = append(cmd.Env, strings.Fields(env)...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	got := relayRun{out: out.String(), err: errOut.String()}
	if err == nil {
		return got
	}
	if got.code = exitCode(err); got.code <= 0 {
		t.Fatalf("the relay: %v\n%s", err, errOut.String())
	}
	return got
}

// WHY: a hook reads what Claude Code gives it on stdin.
func (r relay) given(input string) relay {
	r.input = input
	return r
}

// WHY: what go and the pin's rumblestrip were called with since the last
// look.
func (r relay) calls(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(r.log)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.log, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// WHY: the plugin's hooks run rumblestrip at the commit the repository's
// workflow pins, so the agent's checks are the merge check's. The relay
// installs that binary once, asks its protocol once, and hands it each
// call, with the hook's input, and its exit code. A session's end with
// nothing installed says nothing and installs nothing.
func TestThePluginRunsThePinnedRumblestrip(t *testing.T) {
	r := newRelay(t)
	if got := r.given(`{"reason":"other"}`).run(t, "", "hook", "session-end"); got.code != 0 || got.out+got.err != "" {
		t.Errorf("a session's end, nothing installed, ended %d: %q %q", got.code, got.out, got.err)
	}
	if calls := r.calls(t); calls != "" {
		t.Errorf("a session's end, nothing installed, called:\n%s", calls)
	}
	got := r.given(`{"tool_name":"Bash"}`).run(t, "FAKE_EXIT=2", "hook", "pre-tool")
	if got.code != 2 || got.out != "rumblestrip plugin hook pre-tool\nstdin: {\"tool_name\":\"Bash\"}\n" {
		t.Errorf("the first hook ended %d: %q %q", got.code, got.out, got.err)
	}
	if got := r.run(t, "FAKE_EXIT=3", "app", "installations"); got.code != 3 || got.out != "rumblestrip plugin app installations\n" {
		t.Errorf("app ended %d: %q %q", got.code, got.out, got.err)
	}
	want := "go install github.com/McReaper/rumblestrip-go/cmd/rumblestrip@" + r.commit + "\nrumblestrip plugin protocol\nrumblestrip plugin hook pre-tool\nrumblestrip plugin app installations\n"
	if calls := r.calls(t); calls != want {
		t.Errorf("the relay called:\n%s\nwant:\n%s", calls, want)
	}
}

// WHY: a relay and a binary that call each other differently refuse every
// command and edit, and say who acts: the user updates the plugin when the
// pin is newer, the owner moves the pin when it is older, or from before
// the relay. A session's start tells the agent; its end says nothing. A
// pin that doesn't install leaves nothing behind.
func TestThePluginRefusesAPinItCantRun(t *testing.T) {
	for _, c := range []struct{ who, env, want string }{
		{"a newer pin", "FAKE_PROTOCOL=2", "Rumblestrip abababababab, which this repository pins, is newer than its Claude Code plugin: ask the user to update the plugin, with claude plugin update rumblestrip@rumblestrip-go, then /reload-plugins."},
		{"an older pin", "FAKE_PROTOCOL=0", "Rumblestrip abababababab, which this repository pins, is older than its Claude Code plugin: the owner moves the pin to Rumblestrip's latest release."},
		{"a pin from before the relay", "FAKE_PROTOCOL=none", "Rumblestrip abababababab, which this repository pins, is older than its Claude Code plugin: the owner moves the pin to Rumblestrip's latest release."},
		{"a pin that doesn't install", "FAKE_GO_EXIT=1", "Rumblestrip abababababab didn't install: go install says why above."},
	} {
		r := newRelay(t)
		if got := r.given("{}").run(t, c.env, "hook", "pre-tool"); got.code != 2 || got.err != "rumblestrip: "+c.want+"\n" {
			t.Errorf("with %s, a command ended %d: %q, want %q", c.who, got.code, got.err, c.want)
		}
		if got := r.given("{}").run(t, c.env, "hook", "session-start"); got.code != 0 || got.out != c.want+" Until then, Rumblestrip refuses every command and edit.\n" {
			t.Errorf("with %s, a session's start ended %d: %q", c.who, got.code, got.out)
		}
		if got := r.given("{}").run(t, c.env, "hook", "session-end"); got.code != 0 || got.out+got.err != "" {
			t.Errorf("with %s, a session's end ended %d: %q %q", c.who, got.code, got.out, got.err)
		}
		if strings.Contains(r.calls(t), "rumblestrip plugin hook") {
			t.Errorf("with %s, the relay ran the pin's rumblestrip", c.who)
		}
	}
	failed := newRelay(t)
	failed.given("{}").run(t, "FAKE_GO_EXIT=1", "hook", "pre-tool")
	if left, err := os.ReadDir(filepath.Join(failed.cache, "rumblestrip")); err != nil || len(left) != 0 {
		t.Errorf("a failed install left %v in the cache: %v", left, err)
	}
}

// WHY: outside a repository rumblestrip init set up, there is no version
// to run, and the relay says why.
func TestThePluginNeedsAPinnedRepository(t *testing.T) {
	r := newRelay(t)
	r.dir = t.TempDir()
	if got := r.run(t, "", "check"); got.code != 2 || got.err != "rumblestrip: not in a git repository\n" {
		t.Errorf("outside a repository, check ended %d: %q", got.code, got.err)
	}
	gitIn(t, r.dir, "init", "-q")
	if got := r.run(t, "", "check"); got.code != 2 || !strings.HasSuffix(got.err, "/.github/workflows/rumblestrip.yml pins no Rumblestrip version: the owner runs rumblestrip init.\n") {
		t.Errorf("in a repository with no pin, check ended %d: %q", got.code, got.err)
	}
	if got := r.given("{}").run(t, "", "hook", "session-start"); got.code != 0 || !strings.HasSuffix(got.out, "pins no Rumblestrip version: the owner runs rumblestrip init. Until then, Rumblestrip refuses every command and edit.\n") {
		t.Errorf("in a repository with no pin, a session's start ended %d: %q", got.code, got.out)
	}
}

// WHY: the relay installs the commit rumblestrip reads as the pin, whose
// image that binary then runs. A commented line pins nothing, nor does one
// with more after the release.
func TestThePluginInstallsThePinRumblestripReads(t *testing.T) {
	r := newRelay(t)
	caller := filepath.Join(r.dir, ".github", "workflows", "rumblestrip.yml")
	data, err := os.ReadFile(caller)
	if err != nil {
		t.Fatal(err)
	}
	older := "    uses: McReaper/rumblestrip-go/.github/workflows/rumblestrip-check.yml@" + strings.Repeat("cd", 20) + " # v0.1.0"
	data = append([]byte("#"+older+"\n"+older+" more\n"), data...)
	if err := os.WriteFile(caller, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if v, ok := pin.First(data, "check"); !ok || v.Commit != r.commit {
		t.Fatalf("rumblestrip reads the pin as %+v, want %s", v, r.commit)
	}
	r.given("{}").run(t, "", "hook", "pre-tool")
	if calls := r.calls(t); !strings.HasPrefix(calls, "go install github.com/McReaper/rumblestrip-go/cmd/rumblestrip@"+r.commit+"\n") {
		t.Errorf("the relay called:\n%s\nwant the install of %s first", calls, r.commit)
	}
}

func TestTheAppCodeOwnersHoldTheHarnessAndLeaveTheSpecToTheCheck(t *testing.T) {
	var owned []string
	for l := range strings.Lines(initFiles(t)[".github/CODEOWNERS"]) {
		if p, ok := strings.CutSuffix(strings.TrimSpace(l), " @OWNER"); ok {
			owned = append(owned, p)
		}
	}
	var want []string
	for _, h := range guard.Harness() {
		if !strings.HasPrefix(h, "**/") {
			h = "/" + h
		}
		want = append(want, h)
	}
	if !slices.Contains(owned, "**/.gitattributes") || !slices.Equal(owned, want) {
		t.Errorf("CODEOWNERS owns %q, the guard's harness is %q", owned, want)
	}
}

// WHY: what rumblestrip init writes is what every app's CI runs; it passes the
// workflow gates Rumblestrip holds an app's workflows to.
func TestTheCIInitWritesPassesTheWorkflowGates(t *testing.T) {
	withZizmor(t)
	dir := t.TempDir()
	fs, err := initrepo.Files(initrepo.Options{Version: initrepo.Version{Tag: "v0.2.0", Commit: strings.Repeat("ab", 20)}, Owner: "octo", OwnerEmail: "1+octo@users.noreply.github.com", UpdatesBot: "octo-updates[bot]"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := initrepo.Write(dir, fs); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "add", "-A")
	check(t, nil, findingsOf(t, "actionlint/", dir))
	check(t, nil, findingsOf(t, "zizmor/", dir))
}

// WHY: the plugin is how an app gets Rumblestrip's skills, rules and hooks;
// every file its manifests and hooks name must be there, the wrapper they
// call executable, and each skill named as Claude Code lists it.
func TestThePluginShipsWhatItsManifestsAndHooksName(t *testing.T) {
	var market struct {
		Plugins []struct {
			Name   string `json:"name"`
			Source string `json:"source"`
		} `json:"plugins"`
	}
	readJSON(t, "../.claude-plugin/marketplace.json", &market)
	if len(market.Plugins) != 1 || market.Plugins[0].Name != "rumblestrip" || market.Plugins[0].Source != "./plugin" {
		t.Fatalf("the marketplace: %+v", market)
	}
	var manifest struct {
		Name string `json:"name"`
	}
	readJSON(t, "../plugin/.claude-plugin/plugin.json", &manifest)
	if manifest.Name != "rumblestrip" {
		t.Errorf("the plugin is named %q", manifest.Name)
	}
	for _, script := range []string{"plugin/bin/rumblestrip"} {
		mode, err := exec.CommandContext(t.Context(), "git", "ls-files", "-s", "../"+script).Output()
		if err != nil || !strings.HasPrefix(string(mode), "100755 ") {
			t.Errorf("%s is not executable in git: %q, %v", script, mode, err)
		}
		runIn(t, place{dir: ".."}, "shellcheck", script)
	}
	rules, err := os.ReadFile("../plugin/rules.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile("`rumblestrip:([a-z-]+)`").FindAllStringSubmatch(string(rules), -1) {
		skill, err := os.ReadFile(filepath.Join("../plugin/skills", m[1], "SKILL.md"))
		if err != nil || !strings.Contains(string(skill), "\nname: "+m[1]+"\n") {
			t.Errorf("rules.md names rumblestrip:%s, which no skill of that name holds: %v", m[1], err)
		}
	}
}

func hookRun(t *testing.T, input string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), built(t), append([]string{"hook"}, args...)...)
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	return string(out), exitCode(err)
}

func editOf(t *testing.T, file string) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"tool_name": "Edit", "tool_input": map[string]string{"file_path": filepath.ToSlash(file)}})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// WHY: a rule the agent meets only at the end is learned late; after each
// edit, the package's findings reach it through the hook's exit code 2.
func TestThePostEditHookTellsTheAgentWhatItsEditBroke(t *testing.T) {
	dir := overlay(t, caseNamed(t, "m1-simplicity"))
	out, code := hookRun(t, editOf(t, filepath.Join(dir, "internal/notes/internal/m1case/m1.go")), "post-edit")
	if code != 2 || !strings.Contains(out, "cognitive complexity 11") || !strings.Contains(out, "nested 3 deep") {
		t.Errorf("a broken package: exit %d\n%s", code, out)
	}
	clean, err := filepath.Abs(filepath.Join(cleanDir, "internal/notes/internal/add/add.go"))
	if err != nil {
		t.Fatal(err)
	}
	if out, code := hookRun(t, editOf(t, clean), "post-edit"); code != 0 || out != "" {
		t.Errorf("a clean package: exit %d, said %q", code, out)
	}
	ahead := filepath.Join(dir, "internal/notes/internal/m1case/ahead_test.go")
	if err := os.WriteFile(ahead, []byte("package m1case\n\nimport \"testing\"\n\nfunc TestNotWrittenYet(t *testing.T) { NotWrittenYet() }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, code := hookRun(t, editOf(t, ahead), "post-edit"); code != 0 || out != "" {
		t.Errorf("a test written ahead of its code: exit %d, said %q; want nothing until the package compiles", code, out)
	}
}

// WHY: in Rumblestrip's image, the launcher mounts the repository at
// RUMBLESTRIP_ROOT, and Claude Code still gives the hooks the host's paths,
// a Windows one included: a hook that took them as given would check a
// file that isn't there.
func TestTheHooksReadTheHostsPathsInTheImage(t *testing.T) {
	dir := overlay(t, caseNamed(t, "m1-simplicity"))
	t.Setenv("RUMBLESTRIP_ROOT", dir)
	for host, file := range map[string]string{
		`C:\Users\Dev\app`:  `c:\users\dev\app\internal\notes\internal\m1case\m1.go`,
		"C:/Users/Dev/app/": "/c/Users/Dev/app/internal/notes/internal/m1case/m1.go",
		"/home/dev/app":     "/home/dev/app/internal/notes/internal/m1case/m1.go",
	} {
		t.Setenv("RUMBLESTRIP_HOST_ROOT", host)
		if out, code := hookRun(t, editOf(t, file), "post-edit"); code != 2 || !strings.Contains(out, "cognitive complexity 11") {
			t.Errorf("an edit of %s, the repository at %s on the host: exit %d\n%s", file, host, code, out)
		}
	}
	t.Setenv("RUMBLESTRIP_HOST_ROOT", "/home/dev/app")
	if out, _ := hookRun(t, editOf(t, "/home/dev/application/x.go"), "post-edit"); !strings.Contains(out, filepath.FromSlash("/home/dev/application")) {
		t.Errorf("a file outside the repository is read elsewhere: %s", out)
	}
}

// WHY: GitHub takes a file's owners from the last pattern that matches it,
// so the rereads, listed with no owner after the harness, need no one.
func TestTheAppCodeOwnersLeaveTheRereadsToTheAgent(t *testing.T) {
	lines := slices.Collect(strings.Lines(initFiles(t)[".github/CODEOWNERS"]))
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	harness := slices.Index(lines, "/.rumblestrip/ @OWNER")
	free := slices.Index(lines, "/"+staledocs.File)
	if harness < 0 || free < harness {
		t.Errorf("CODEOWNERS must list /%s with no owner after /.rumblestrip/:\n%s", staledocs.File, strings.Join(lines, "\n"))
	}
}

// WHY: run gives every process Rumblestrip starts a deadline, so a hung
// tool can't hang the hook or the gate that started it. A process started
// anywhere else would have none. Elsewhere, os/exec may only look a tool
// up, which starts nothing.
func TestOnlyRunStartsAProcess(t *testing.T) {
	var found []string
	for _, root := range []string{"../cmd", "../internal"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				found = append(found, startsAProcess(t, path)...)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(found) > 0 {
		t.Errorf("only internal/platform/run starts a process:\n%s", strings.Join(found, "\n"))
	}
}

func startsAProcess(t *testing.T, path string) []string {
	t.Helper()
	slash := filepath.ToSlash(path)
	if !strings.HasSuffix(slash, ".go") || strings.HasSuffix(slash, "_test.go") || strings.Contains(slash, "/testdata/") || strings.HasPrefix(slash, "../internal/platform/run/") {
		return nil
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	names := processImports(t, f)
	var found []string
	if names["."] != "" {
		found = append(found, slash+": a dot import of "+names["."])
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if door := processDoor(n, names); door != "" {
			found = append(found, fset.Position(n.Pos()).String()+": "+door)
		}
		return true
	})
	return found
}

// WHY: an import may rename os or os/exec; the name it gives is what the
// file's code calls.
func processImports(t *testing.T, f *ast.File) map[string]string {
	t.Helper()
	names := map[string]string{}
	for _, imp := range f.Imports {
		pkg, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			t.Fatal(err)
		}
		name := pkg[strings.LastIndex(pkg, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if pkg == "os" || pkg == "os/exec" {
			names[name] = pkg
		}
	}
	return names
}

// WHY: exec.Command, exec.CommandContext and exec.Cmd each start a process
// or build one; os.StartProcess starts one.
func processDoor(n ast.Node, names map[string]string) string {
	sel, ok := n.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	x, ok := sel.X.(*ast.Ident)
	if !ok {
		return ""
	}
	switch names[x.Name] {
	case "os/exec":
		if sel.Sel.Name != "LookPath" {
			return "exec." + sel.Sel.Name
		}
	case "os":
		if sel.Sel.Name == "StartProcess" {
			return "os.StartProcess"
		}
	}
	return ""
}
