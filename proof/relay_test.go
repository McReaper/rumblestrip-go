package proof_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/initrepo"
	"github.com/McReaper/rumblestrip-go/internal/pin"
)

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
	parallel(t)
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
	parallel(t)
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
	parallel(t)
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
	parallel(t)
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

// WHY: the plugin is how an app gets Rumblestrip's skills, rules and hooks;
// every file its manifests and hooks name must be there, the wrapper they
// call executable, and each skill named as Claude Code lists it.
func TestThePluginShipsWhatItsManifestsAndHooksName(t *testing.T) {
	parallel(t)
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
