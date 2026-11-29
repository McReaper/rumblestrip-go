package proof_test

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/initrepo"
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

func TestRumblestripsRulesetLetsOnlyTheOwnerMergeAnApprovedCheckedChange(t *testing.T) {
	var r ruleset
	readJSON(t, "../.github/ruleset.json", &r)
	var types []string
	for _, rule := range r.Rules {
		types = append(types, rule.Type)
		if rule.Type == "pull_request" {
			// WHY: the merge needs an approval of the last push; earlier
			// approvals stay on record for the merge check, which keeps a
			// protected file approved while its content is the one approved.
			for _, p := range []string{`"require_code_owner_review": true`, `"dismiss_stale_reviews_on_push": false`, `"require_last_push_approval": true`} {
				if !strings.Contains(string(rule.Parameters), p) {
					t.Errorf("pull_request rule lacks %s", p)
				}
			}
		}
	}
	for _, want := range []string{"update", "pull_request", "required_status_checks", "non_fast_forward", "deletion"} {
		if !slices.Contains(types, want) {
			t.Errorf("the ruleset lacks a %s rule", want)
		}
	}
	if len(r.BypassActors) != 1 || r.BypassActors[0].BypassMode != "pull_request" {
		t.Errorf("only the admin role may bypass, through a pull request: %+v", r.BypassActors)
	}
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
// job's token. The review sheet's job alone writes statuses.
func TestOnlyTheReviewSheetsJobPostsTheOwnersApproval(t *testing.T) {
	for id, body := range jobs(t, "../.github/workflows/rumblestrip-check.yml") {
		writes := strings.Contains(body, "statuses: write")
		if writes != (id == "review") {
			t.Errorf("job %s writes statuses: %v", id, writes)
		}
	}
	review := jobs(t, "../.github/workflows/rumblestrip-check.yml")["review"]
	if !strings.Contains(review, `-f context="`+approvalStatus+`"`) || strings.Contains(review, "go test") || strings.Contains(review, "rumblestrip check") {
		t.Errorf("the review sheet's job doesn't post %q, or runs the change's code:\n%s", approvalStatus, review)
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
	fs, err := initrepo.Files(initrepo.Options{Version: initrepo.Version{Tag: "v0.2.0", Commit: strings.Repeat("ab", 20)}, Owner: "OWNER", OwnerEmail: "1+OWNER@users.noreply.github.com"})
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
// a deny rule's text misses (git -C . push). The session's end hook runs
// when Claude Code exits, not on /clear or /resume, which go on in the same
// process.
func TestTheAgentSettingsDenyBypassesAndThePluginRunsRumblestripsHooks(t *testing.T) {
	var project, managed, plugin claudeSettings
	if err := json.Unmarshal([]byte(initFiles(t)[".claude/settings.json"]), &project); err != nil {
		t.Fatal(err)
	}
	readJSON(t, "../docs/managed-settings.json", &managed)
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
	for event, command := range map[string]string{"PreToolUse": "hook pre-tool", "PostToolUse": "hook post-edit", "Stop": "hook stop", "SessionEnd": "hook session-end"} {
		groups := plugin.Hooks[event]
		if len(groups) == 0 || len(groups[0].Hooks) == 0 || !strings.Contains(groups[0].Hooks[0].Command, `"${CLAUDE_PLUGIN_ROOT}/bin/rumblestrip" `+command) {
			t.Errorf("the plugin's %s hook does not run rumblestrip %s: %+v", event, command, groups)
		}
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

// WHY: the commit on the default branch is Rumblestrip's merge job's; the
// agent's own commits and pull requests name Rumblestrip, not Claude, without
// a prompt saying so.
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
	if a.Commit != "Co-authored-by: OWNER <1+OWNER@users.noreply.github.com>\nBuilt-with: Rumblestrip <https://github.com/McReaper/rumblestrip-go>" ||
		!strings.HasSuffix(a.PR, "Built with [Rumblestrip](https://github.com/McReaper/rumblestrip-go)") ||
		a.SessionURL == nil || *a.SessionURL {
		t.Errorf("attribution = %+v", a)
	}
}

// WHY: plugin/bin/rumblestrip runs in a repository rumblestrip init set
// up, with a go, a docker and a uname on the PATH that say how they were
// called; docker keeps each container's state and whether the image was
// pulled in files, and its exec reads all its stdin, as docker exec
// --interactive may, and says what it read, or tells whether a check runs
// in a container: one FAKE_BUSY names. go install writes a rumblestrip that
// says how it was called and ends with FAKE_HOST_EXIT, but app env, which
// prints the App's environment, or fails without its key.
type launcher struct{ dir, fakes, tmp, log, golog, ghlog, commit, input string }

const fakeGo = `#!/bin/sh
echo "go $*" >> "$FAKE_GO_LOG"
cat > "$GOBIN/rumblestrip" <<'EOF'
#!/bin/sh
case "$1 $2" in
  "app env")
    if [ "${FAKE_HOST_EXIT:-0}" != 0 ]; then
      echo "rumblestrip: the key of the App isn't on this machine" >&2
      exit "$FAKE_HOST_EXIT"
    fi
    echo "export GH_TOKEN=ghs_app GIT_AUTHOR_NAME='app[bot]'" ;;
  *)
    echo "host rumblestrip $*"
    exit "${FAKE_HOST_EXIT:-0}" ;;
esac
EOF
chmod +x "$GOBIN/rumblestrip"
`

const fakeDocker = `#!/bin/sh
echo "docker $*" >> "$FAKE_DOCKER_LOG"
[ "${FAKE_DOCKER-}" != down ] || exit 1
for last; do :; done
case $1 in
  image) [ -e "$FAKE_DOCKER_LOG.image" ] ;;
  pull) touch "$FAKE_DOCKER_LOG.image" ;;
  inspect) cat "$FAKE_DOCKER_LOG.$last" 2>/dev/null ;;
  ps)
    for f in "$FAKE_DOCKER_LOG".rumblestrip-*; do
      [ ! -e "$f" ] || echo "${f#"$FAKE_DOCKER_LOG".}"
    done ;;
  run)
    if [ "${FAKE_RUN-}" = fail ]; then
      echo "no space left on device" >&2
      exit 125
    fi
    while [ "$1" != --name ]; do shift; done
    echo running > "$FAKE_DOCKER_LOG.$2" ;;
  rm | stop) rm -f "$FAKE_DOCKER_LOG.$last" ;;
  exec)
    if [ "$2" != --interactive ]; then
      [ -e "$FAKE_DOCKER_LOG.$2" ] || exit 1
      case " ${FAKE_BUSY-} " in *" $2 "*) exit 1 ;; esac
      exit 0
    fi
    in=$(cat)
    if [ "${FAKE_EXEC-}" = gone ]; then
      rm -f "$FAKE_DOCKER_LOG".rumblestrip-*
      exit 1
    fi
    echo "docker $*"
    [ -z "$in" ] || echo "stdin: $in"
    [ "${FAKE_EXEC-}" != refuse ] || exit 2 ;;
esac
`

const fakeGh = `#!/bin/sh
echo "gh $*" >> "$FAKE_GH_LOG"
[ -z "${GH_TOKEN-}" ] || echo "gh with GH_TOKEN $*" >> "$FAKE_GH_LOG"
case "$1 $2" in
  "--version ") echo "gh version ${FAKE_GH_VERSION:-2.106.0} (2026-11-25)" ;;
  "extension list") if [ -e "$FAKE_GH_LOG.stack" ]; then echo "gh stack	github/gh-stack	v0.3.0"; fi ;;
  "extension install") touch "$FAKE_GH_LOG.stack" ;;
esac
`

const fakeUname = `#!/bin/sh
case $1 in
  -m) echo "${FAKE_ARCH:-x86_64}" ;;
  -s) echo "${FAKE_OS:-Linux}" ;;
esac
`

func newLauncher(t *testing.T) launcher {
	t.Helper()
	l := launcher{dir: t.TempDir(), fakes: t.TempDir(), tmp: t.TempDir(), commit: strings.Repeat("ab", 20)}
	l.log = filepath.Join(l.tmp, "docker.log")
	l.golog = filepath.Join(l.tmp, "go.log")
	l.ghlog = filepath.Join(l.tmp, "gh.log")
	fs, err := initrepo.Files(initrepo.Options{Version: initrepo.Version{Tag: "v0.3.0", Commit: l.commit}, Owner: "octo", OwnerEmail: "1+octo@users.noreply.github.com"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := initrepo.Write(l.dir, fs); err != nil {
		t.Fatal(err)
	}
	gitIn(t, l.dir, "init", "-q")
	gitIn(t, l.dir, "add", "-A")
	gitIn(t, l.dir, "commit", "-q", "-m", "init")
	fakes := map[string]string{"go": fakeGo, "docker": fakeDocker, "uname": fakeUname, "gh": fakeGh}
	for name, script := range fakes {
		if err := os.WriteFile(filepath.Join(l.fakes, name), []byte(script), 0o600); err != nil {
			t.Fatal(err)
		}
		runIn(t, place{dir: l.fakes}, "chmod", "+x", name)
	}
	l.calls(t)
	return l
}

// WHY: env sets the fakes: FAKE_DOCKER=down has Docker not running,
// FAKE_RUN=fail its container fail to start, FAKE_EXEC says how docker exec
// ends, FAKE_BUSY which containers a check runs in, FAKE_HOST_EXIT how the
// host's rumblestrip ends, FAKE_OS and FAKE_ARCH what uname says,
// FAKE_GH_VERSION which gh is installed.
func (l launcher) run(t *testing.T, env string, args ...string) (string, int) {
	t.Helper()
	path, err := filepath.Abs("../plugin/bin/rumblestrip")
	if err != nil {
		t.Fatal(err)
	}
	script := `PATH="$(cd "$1" && pwd):$PATH"; l=$2; shift 2; exec "$l" "$@"`
	cmd := exec.CommandContext(t.Context(), "sh", append([]string{"-c", script, "sh", filepath.ToSlash(l.fakes), filepath.ToSlash(path)}, args...)...)
	cmd.Dir = l.dir
	cmd.Stdin = strings.NewReader(l.input)
	cmd.Env = append(os.Environ(), "FAKE_DOCKER_LOG="+filepath.ToSlash(l.log), "FAKE_GO_LOG="+filepath.ToSlash(l.golog), "FAKE_GH_LOG="+filepath.ToSlash(l.ghlog), "XDG_CACHE_HOME="+filepath.ToSlash(filepath.Join(l.tmp, "cache")))
	cmd.Env = append(cmd.Env, strings.Fields(env)...)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	if code := exitCode(err); code > 0 {
		return string(out), code
	}
	t.Fatalf("the launcher: %v\n%s", err, out)
	return "", 0
}

// WHY: a hook reads what Claude Code gives it on stdin.
func (l launcher) given(input string) launcher {
	l.input = input
	return l
}

// WHY: what docker was called with since the last look.
func (l launcher) calls(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(l.log)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.WriteFile(l.log, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// WHY: what gh was called with: setup installs gh stack through it.
func (l launcher) ghCalls(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(l.ghlog)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

// WHY: how many times go installed the pinned rumblestrip.
func (l launcher) installs(t *testing.T) int {
	t.Helper()
	data, err := os.ReadFile(l.golog)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Count(string(data), "go install github.com/McReaper/rumblestrip-go/cmd/rumblestrip@"+l.commit+"\n")
}

// WHY: the plugin's hooks run rumblestrip at the commit the repository's
// workflow pins, so the agent's checks are the merge check's; a launcher
// that misreads the pin runs nothing, and every hook fails. The checks run
// in the image of that commit, which holds every tool at CI's versions, and
// pr on the host, which holds the credentials; rumblestrip setup pulls the
// one and installs the other, once for the pin. The host's exit code is the
// command's.
func launcherRunsThePinnedVersion(t *testing.T) {
	t.Helper()
	l := newLauncher(t)
	image := "ghcr.io/mcreaper/rumblestrip:sha-" + l.commit
	launcherRefusesUntilSetup(t, l)
	for _, env := range []string{"GH_TOKEN=rumblestrip-no-app-token", ""} {
		if out, code := l.run(t, env, "setup"); code != 0 || !strings.HasSuffix(out, " is set up: its checks run in "+image+", and gh stack is installed.\n") {
			t.Errorf("setup ended %d: %q", code, out)
		}
	}
	if calls := l.calls(t); !strings.Contains(calls, "docker pull "+image+"\n") {
		t.Errorf("setup pulled no image:\n%s", calls)
	}
	if n := l.installs(t); n != 1 {
		t.Errorf("go installed rumblestrip %d times for one pin, want once", n)
	}
	if out, code := l.run(t, "FAKE_HOST_EXIT=3", "app", "installations"); code != 3 || out != "host rumblestrip app installations\n" {
		t.Errorf("app, which needs the host's credentials, ran %q and ended %d", out, code)
	}
	if n := strings.Count(l.ghCalls(t), "gh extension install github/gh-stack --pin v0.3.0\n"); n != 1 {
		t.Errorf("setup installed gh stack %d times, want once, at the pinned version", n)
	}
	if calls := l.ghCalls(t); strings.Contains(calls, "gh with GH_TOKEN") {
		t.Errorf("setup called gh with the agent's GH_TOKEN, not as the user:\n%s", calls)
	}
	launcherHasTheAgentActAsTheApp(t, l)
	launcherRunsChecksInTheImage(t, l, image)
}

// WHY: the agent's gh and git act as the App whichever gh it runs: at a
// session's start, the launcher has Claude Code read app env on the host
// before each of the agent's commands, once however often the session
// resumes, and says nothing. While the App can't act, the agent's gh gets a
// token that works nowhere, never the owner's account, and the hooks refuse
// every command and edit but setup, saying why, as setup does.
func launcherHasTheAgentActAsTheApp(t *testing.T, l launcher) {
	t.Helper()
	envFile := filepath.ToSlash(filepath.Join(t.TempDir(), "env.sh"))
	for range 2 {
		if out, code := l.given("{}").run(t, "CLAUDE_ENV_FILE="+envFile, "hook", "session-start"); code != 0 || strings.Contains(out, "acts on GitHub") {
			t.Errorf("a session's start with the App at hand ended %d: %q", code, out)
		}
	}
	data, err := os.ReadFile(envFile)
	if err != nil || strings.Count(string(data), " app env ") != 1 {
		t.Fatalf("after a session's start and its resume, the env file reads %q: %v, want app env once", data, err)
	}
	agent := func(env string) string {
		cmd := exec.CommandContext(t.Context(), "sh", "-c", `. "$1"; printf '%s %s' "$GH_TOKEN" "${GIT_AUTHOR_NAME-}"`, "sh", envFile)
		cmd.Env = append(os.Environ(), env)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("an agent's command: %v", err)
		}
		return string(out)
	}
	if got := agent("FAKE_HOST_EXIT=0"); got != "ghs_app app[bot]" {
		t.Errorf("an agent's command has GH_TOKEN and its author %q, want what app env printed", got)
	}
	if got := agent("FAKE_HOST_EXIT=1"); got != "rumblestrip-no-app-token " {
		t.Errorf("with no App to act as, an agent's command has GH_TOKEN and its author %q, want a token that works nowhere", got)
	}
	why := "The agent acts on GitHub as the App this repository names, and can't now: the key of the App isn't on this machine."
	for _, c := range []struct {
		who, input string
		args       []string
		code       int
		want       string
	}{
		{"a session's start", "{}", []string{"hook", "session-start"}, 0, why + " Until then, Rumblestrip refuses every command and edit but rumblestrip setup.\n"},
		{"a command", `{"tool_name":"Bash","tool_input":{"command":"gh pr create"}}`, []string{"hook", "pre-tool"}, 2, "rumblestrip: " + why + "\n"},
		{"rumblestrip setup", `{"tool_name":"Bash","tool_input":{"command":"rumblestrip setup"}}`, []string{"hook", "pre-tool"}, 0, ""},
		{"setup", "", []string{"setup"}, 1, "rumblestrip: " + why + "\n"},
	} {
		if out, code := l.given(c.input).run(t, "FAKE_HOST_EXIT=1", c.args...); code != c.code || !strings.HasSuffix(out, c.want) {
			t.Errorf("with no App to act as, %s ended %d, want %d: %q, want %q", c.who, code, c.code, out, c.want)
		}
	}
	bin := filepath.Join(l.tmp, "cache", "rumblestrip", l.commit)
	if err := os.Rename(bin, bin+".away"); err != nil {
		t.Fatal(err)
	}
	if out, code := l.given(`{}`).run(t, "", "hook", "stop"); code != 2 || !strings.Contains(out, "isn't installed on this machine: run rumblestrip setup, which installs it.") {
		t.Errorf("with no rumblestrip for the pin on the machine, a hook ended %d: %q", code, out)
	}
	if err := os.Rename(bin+".away", bin); err != nil {
		t.Fatal(err)
	}
}

// WHY: until rumblestrip setup has pulled the pin's image, the agent never
// works unchecked: every hook refuses with exit code 2, the one Claude Code
// blocks on, but on setup itself, the agent's second try to stop, and a
// session's start, which tells the agent why; setup refuses where the image
// can't run, on arm64 and in a submodule, whose git directory names its
// working tree by its host path, and with a gh that would show the agent's
// token. Nothing is pulled or installed behind the user's back.
func launcherRefusesUntilSetup(t *testing.T, l launcher) {
	t.Helper()
	bash := func(command string) string {
		return `{"tool_name":"Bash","tool_input":{"command":"` + command + `"}}`
	}
	push := bash("git push origin main")
	pull := "run rumblestrip setup, which pulls it"
	super := t.TempDir()
	gitIn(t, super, "init", "-q")
	gitIn(t, super, "-c", "protocol.file.allow=always", "submodule", "add", "-q", filepath.ToSlash(l.dir), "app")
	submodule := l
	submodule.dir = filepath.Join(super, "app")
	for _, c := range []struct {
		who   string
		l     launcher
		env   string
		input string
		args  []string
		code  int
		want  string
	}{
		{"a command", l, "", push, []string{"hook", "pre-tool"}, 2, pull},
		{"rumblestrip setup", l, "", bash("rumblestrip setup"), []string{"hook", "pre-tool"}, 0, ""},
		{"rumblestrip setup and a push", l, "", bash("rumblestrip setup; git push origin main"), []string{"hook", "pre-tool"}, 2, pull},
		{"an edit", l, "", editOf(t, filepath.Join(l.dir, "main.go")), []string{"hook", "post-edit"}, 2, pull},
		{"the agent's first try to stop", l, "", `{"stop_hook_active":false}`, []string{"hook", "stop"}, 2, pull},
		{"its second try", l, "", `{"stop_hook_active": true}`, []string{"hook", "stop"}, 0, ""},
		{"a session's start", l, "", "{}", []string{"hook", "session-start"}, 0, "Until then, Rumblestrip refuses every command and edit but rumblestrip setup."},
		{"app", l, "", "", []string{"app", "installations"}, 1, "isn't installed on this machine: run rumblestrip setup"},
		{"a command, Docker not running,", l, "FAKE_DOCKER=down", push, []string{"hook", "pre-tool"}, 2, "Docker isn't running"},
		{"setup, Docker not running,", l, "FAKE_DOCKER=down", "", []string{"setup"}, 1, "Docker isn't running"},
		{"a command on an arm64 machine", l, "FAKE_ARCH=arm64", push, []string{"hook", "pre-tool"}, 2, "built for x86-64 only, and this machine is arm64"},
		{"setup on an arm64 machine", l, "FAKE_ARCH=arm64", "", []string{"setup"}, 1, "built for x86-64 only"},
		{"a command in a submodule", submodule, "", push, []string{"hook", "pre-tool"}, 2, "can't use a submodule's git directory"},
		{"setup in a submodule", submodule, "", "", []string{"setup"}, 1, "can't use a submodule's git directory"},
		{"setup with gh 2.89", l, "FAKE_GH_VERSION=2.89.0", "", []string{"setup"}, 1, "rumblestrip: gh 2.89 shows most of the agent's token in gh auth status: ask the user to update gh to 2.97 or later, then run rumblestrip setup."},
		{"setup with gh 1.99", l, "FAKE_GH_VERSION=1.99.0", "", []string{"setup"}, 1, "rumblestrip: gh 1.99 shows"},
	} {
		out, code := c.l.given(c.input).run(t, c.env, c.args...)
		if code != c.code || (c.want == "") != (out == "") || !strings.Contains(out, c.want) {
			t.Errorf("before setup, %s ended %d, want %d: %q", c.who, code, c.code, out)
		}
	}
	if calls := l.calls(t); strings.Contains(calls, "docker pull") || strings.Contains(calls, "docker run") {
		t.Errorf("before setup, the hooks called:\n%s", calls)
	}
	if n := l.installs(t); n != 0 {
		t.Errorf("before setup, go installed rumblestrip %d times", n)
	}
}

// WHY: the first check starts the repository's container, as the user but
// on Windows; the next ones go on with it, paying one docker inspect and no
// look at the image. A hook gets its input, and a refusal comes back with
// its code; a check whose container stopped under it, or never started, is
// refused, and says why, and the agent still stops on its second try,
// though docker read the hook's input.
//
// A linked worktree's container mounts the main checkout's git directory,
// and its own .git names the worktree's place in it, while the host's stays
// as git wrote it.
func launcherRunsChecksInTheImage(t *testing.T, l launcher, image string) {
	t.Helper()
	l.given(`{"reason":"other"}`).run(t, "", "hook", "session-end")
	l.calls(t)
	stop := `{"stop_hook_active":false}`
	out, _ := l.given(stop).run(t, "", "hook", "stop")
	container := regexp.MustCompile(` (rumblestrip-\d+-` + l.commit[:12] + `) rumblestrip hook stop\nstdin: ` + regexp.QuoteMeta(stop) + `\n$`).FindStringSubmatch(out)
	if !strings.HasPrefix(out, "docker exec --interactive --workdir /work/ ") || !strings.Contains(out, " --env RUMBLESTRIP_ROOT=/work ") || container == nil {
		t.Fatalf("a hook with the image pulled ran %q", out)
	}
	started := regexp.MustCompile(`docker run --detach --rm --init --name ` + container[1] + ` --mount type=bind,source=\S+,target=/work --volume rumblestrip-go:/go --user \d+:\d+ ` + regexp.QuoteMeta(image) + ` sleep infinity\n`)
	if calls := l.calls(t); !started.MatchString(calls) {
		t.Errorf("the first hook started no container as the user:\n%s", calls)
	}
	out, _ = l.run(t, "", "check")
	if calls := l.calls(t); !strings.HasPrefix(out, "docker exec ") || calls != "docker inspect --format {{.State.Status}} "+container[1]+"\n"+out {
		t.Errorf("a check with the container up ran %q, and docker:\n%s", out, calls)
	}
	if out, code := l.run(t, "FAKE_EXEC=refuse", "hook", "pre-tool"); code != 2 || !strings.HasPrefix(out, "docker exec ") {
		t.Errorf("a refusal in the image ended %d: %q", code, out)
	}
	for _, c := range []struct{ env, want string }{
		{"FAKE_EXEC=gone", "rumblestrip: Rumblestrip's container stopped during the check: run it again.\n"},
		{"FAKE_RUN=fail", "rumblestrip: Rumblestrip's container didn't start: no space left on device\n"},
	} {
		if out, code := l.given(stop).run(t, c.env, "hook", "stop"); code != 2 || !strings.HasSuffix(out, c.want) {
			t.Errorf("with %s, the stop hook ended %d: %q, want %q", c.env, code, out, c.want)
		}
		if out, code := l.given(`{"stop_hook_active": true}`).run(t, c.env, "hook", "stop"); code != 0 {
			t.Errorf("with %s, the agent's second try to stop ended %d: %q", c.env, code, out)
		}
	}
	l.calls(t)
	out, _ = l.run(t, "FAKE_OS=MINGW64_NT-10.0-26200", "check")
	if calls := l.calls(t); !strings.HasPrefix(out, "docker exec ") || !strings.Contains(calls, "docker run --detach ") || strings.Contains(calls, "--user") {
		t.Errorf("on Windows, a check ran %q, and docker:\n%s", out, calls)
	}
	launcherStopsContainersWithTheirSession(t, l, container[1])
	launcherMountsAWorktreesGitDirectory(t, l)
	launcherStopsCheckingWhatPassed(t, l)
}

// WHY: the stop hook checks the agent's work once. None, the branch and its
// files as on the base, owes no check; nor does a state a check passed in,
// the stop hook's or rumblestrip check's with its defaults alone. A change,
// a file added, or a check that failed, owes one again, and the agent's
// second try to stop goes through without one.
func launcherStopsCheckingWhatPassed(t *testing.T, l launcher) {
	t.Helper()
	gitIn(t, l.dir, "update-ref", "refs/remotes/origin/main", "HEAD")
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(l.dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	stop := l.given(`{"stop_hook_active":false}`)
	for _, c := range []struct {
		step   string
		file   string
		env    string
		checks bool
	}{
		{"nothing done since the base", "", "", false},
		{"a file added", "notes.txt", "", true},
		{"the same state again", "", "", false},
		{"a change that fails", "notes.txt", "FAKE_EXEC=refuse", true},
		{"the same state, since it failed", "", "", true},
		{"the same state, now that it passed", "", "", false},
	} {
		if c.file != "" {
			write(c.file, c.step+"\n")
		}
		l.calls(t)
		stop.run(t, c.env, "hook", "stop", "--base", "origin/main")
		if checks := strings.Contains(l.calls(t), " rumblestrip hook stop "); checks != c.checks {
			t.Errorf("after %s, the stop hook checked: %t, want %t", c.step, checks, c.checks)
		}
	}
	for _, c := range []struct {
		args   []string
		checks bool
	}{{[]string{"check"}, false}, {[]string{"check", "--only", "gitleaks"}, true}} {
		write("notes.txt", strings.Join(c.args, " ")+"\n")
		l.run(t, "", c.args...)
		l.calls(t)
		stop.run(t, "", "hook", "stop", "--base", "origin/main")
		if checks := strings.Contains(l.calls(t), " rumblestrip hook stop "); checks != c.checks {
			t.Errorf("after rumblestrip %s passed, the stop hook checked: %t, want %t", strings.Join(c.args, " "), checks, c.checks)
		}
	}
	write("notes.txt", "a last change\n")
	l.calls(t)
	if out, code := l.given(`{"stop_hook_active": true}`).run(t, "", "hook", "stop", "--base", "origin/main"); code != 0 || out != "" || l.calls(t) != "" {
		t.Errorf("the agent's second try to stop ended %d: %q", code, out)
	}
}

// WHY: a session's end stops the repository's container, even with a check
// running in it, as its own stop hook leaves one when the user exits, and
// says nothing, Docker running or not. A
// session's start stops the containers sessions left when they ended
// without their end hook, but its repository's, which it goes on with,
// those a check runs in, and any container not Rumblestrip's.
func launcherStopsContainersWithTheirSession(t *testing.T, l launcher, own string) {
	t.Helper()
	up := func(name string) bool {
		_, err := os.Stat(l.log + "." + name)
		return err == nil
	}
	left, busy, other := "rumblestrip-1-0123456789ab", "rumblestrip-2-0123456789ab", "rumblestrip-notes"
	for _, name := range []string{left, busy, other} {
		if err := os.WriteFile(l.log+"."+name, []byte("running\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	l.calls(t)
	l.given("{}").run(t, "FAKE_BUSY="+busy, "hook", "session-start")
	if calls := l.calls(t); strings.Contains(calls, "docker run ") {
		t.Errorf("a session's start started the repository's container again:\n%s", calls)
	}
	for name, want := range map[string]bool{own: true, left: false, busy: true, other: true} {
		if up(name) != want {
			t.Errorf("after a session's start, %s is up: %t, want %t", name, !want, want)
		}
	}
	end := l.given(`{"reason":"prompt_input_exit"}`)
	for _, c := range []struct {
		env string
		up  bool
	}{{"FAKE_DOCKER=down", true}, {"FAKE_BUSY=" + own, false}, {"", false}} {
		if out, code := end.run(t, c.env, "hook", "session-end"); code != 0 || out != "" || up(own) != c.up {
			t.Errorf("with %q, a session's end ended %d: %q, and the repository's container is up: %t, want %t", c.env, code, out, up(own), c.up)
		}
	}
	for _, name := range []string{busy, other} {
		if err := os.Remove(l.log + "." + name); err != nil {
			t.Fatal(err)
		}
	}
}

func launcherMountsAWorktreesGitDirectory(t *testing.T, l launcher) {
	t.Helper()
	worktree := l
	worktree.dir = filepath.Join(t.TempDir(), "worktree")
	gitIn(t, l.dir, "worktree", "add", "-q", worktree.dir)
	host, err := os.ReadFile(filepath.Join(worktree.dir, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	out, _ := worktree.run(t, "", "guard")
	calls := l.calls(t)
	mounts := regexp.MustCompile(` --mount type=bind,source=(\S+),target=/git --mount type=bind,source=(\S+),target=/work/\.git `).FindStringSubmatch(calls)
	if !strings.HasPrefix(out, "docker exec ") || mounts == nil {
		t.Fatalf("in a linked worktree, guard ran %q, and docker:\n%s", out, calls)
	}
	common, err := os.Stat(mounts[1])
	if main, err2 := os.Stat(filepath.Join(l.dir, ".git")); err != nil || err2 != nil || !os.SameFile(common, main) {
		t.Errorf("the worktree's container mounts %s at /git, not the main checkout's git directory: %v, %v", mounts[1], err, err2)
	}
	if data, err := os.ReadFile(mounts[2]); err != nil || string(data) != "gitdir: /git/worktrees/worktree\n" {
		t.Errorf("the container's .git reads %q: %v", data, err)
	}
	if after, err := os.ReadFile(filepath.Join(worktree.dir, ".git")); err != nil || string(after) != string(host) {
		t.Errorf("the host's .git went from %q to %q: %v", host, after, err)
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
		want = append(want, "/"+h)
	}
	if !slices.Equal(owned, want) {
		t.Errorf("CODEOWNERS owns %q, the guard's harness is %q", owned, want)
	}
}

// WHY: what rumblestrip init writes is what every app's CI runs; it passes the
// workflow gates Rumblestrip holds an app's workflows to.
func TestTheCIInitWritesPassesTheWorkflowGates(t *testing.T) {
	withZizmor(t)
	dir := t.TempDir()
	fs, err := initrepo.Files(initrepo.Options{Version: initrepo.Version{Tag: "v0.2.0", Commit: strings.Repeat("ab", 20)}, Owner: "octo", OwnerEmail: "1+octo@users.noreply.github.com"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := initrepo.Write(dir, fs); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "add", "-A")
	check(t, nil, actionlintFindings(t, dir))
	check(t, nil, zizmorFindings(t, dir))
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
	launcherRunsThePinnedVersion(t)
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
	cmd := exec.CommandContext(t.Context(), built(t, "rumblestrip"), append([]string{"hook"}, args...)...)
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

func TestTheStopHookLetsTheAgentStopOnItsSecondTry(t *testing.T) {
	if out, code := hookRun(t, `{"cwd":".","stop_hook_active":true}`, "stop"); code != 0 {
		t.Errorf("stop_hook_active: exit %d\n%s", code, out)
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
