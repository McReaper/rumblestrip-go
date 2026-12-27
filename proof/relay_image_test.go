package proof_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// WHY: Rumblestrip's image has no Docker, so the proofs that run in it
// can't start one. ci.yml's step builds this proof and this commit's
// rumblestrip in the image, for its runner, and runs the proof there, with
// that rumblestrip as PROOF_RUMBLESTRIP, on the image ci.yml built.
const (
	hooksStep = "Run the plugin's hooks in the image, as on the agent's machine"
	ciImage   = "rumblestrip:ci"
)

// WHY: the plugin's relay, with the real Docker, on an app made from the
// template: the rumblestrip it runs is this commit's, and the image it
// starts is the one ci.yml built, tagged as the commit the app pins.
// Without that rumblestrip, as in the image, the proof shows that ci.yml
// runs it with one.
func TestThePluginsHooksRunInThePinsImage(t *testing.T) {
	parallel(t)
	rumblestrip := os.Getenv("PROOF_RUMBLESTRIP")
	if rumblestrip == "" {
		ciRunsTheHooksProof(t)
		return
	}
	app := newImageApp(t, rumblestrip)
	app.refusesUntilThePinsImageIsHere(t)
	app.guardsInThePinsImage(t)
	app.sessionStopsItsContainers(t)
}

// WHY: the step runs this proof on the runner, with nothing that lets it
// pass unrun: no condition, no error it lets through, and the run must
// say the proof passed. A commented line runs nothing.
func ciRunsTheHooksProof(t *testing.T) {
	t.Helper()
	workflow := readFile(t, ciWorkflow)
	if !strings.Contains(workflow, "\n          tags: "+ciImage+"\n") {
		t.Errorf("ci.yml builds no image %s", ciImage)
	}
	_, rest, _ := strings.Cut(workflow, "- name: "+hooksStep+"\n")
	if block := "\n" + indented(rest, "        "); strings.Contains(block, "\n        if:") || strings.Contains(block, "\n        continue-on-error:") {
		t.Errorf("ci.yml's step %q can let this proof pass unrun:%s", hooksStep, block)
	}
	s := stepRun(t, ciWorkflow, hooksStep)
	for _, want := range []string{
		"docker exec --env CGO_ENABLED=0 ci go test -c -o /tmp/proof.test ./proof/",
		`PROOF_RUMBLESTRIP="$RUNNER_TEMP/rumblestrip" "$RUNNER_TEMP/proof.test" -test.run '^` + t.Name() + `$' -test.v | tee "$RUNNER_TEMP/hooks.log"`,
		"grep -- '--- PASS: " + t.Name() + `' "$RUNNER_TEMP/hooks.log"`,
	} {
		if !slices.Contains(strings.Split(s.script, "\n"), want) {
			t.Errorf("ci.yml's step %q lacks the line %q, to run this proof on its runner:\n%s", hooksStep, want, s.script)
		}
	}
}

// WHY: an app made from the template, committed, whose workflow pins a
// commit no image on the machine is tagged as yet, so the proof's
// containers and tag are its own. The relay installs the pin's rumblestrip
// with go install, which can't fetch a pull request's merge commit: this
// commit's, in the relay's cache, takes its place.
type imageApp struct{ dir, base, pin, cache string }

func newImageApp(t *testing.T, rumblestrip string) imageApp {
	t.Helper()
	pin := make([]byte, 20)
	if _, err := rand.Read(pin); err != nil {
		t.Fatal(err)
	}
	a := imageApp{dir: filepath.Join(t.TempDir(), "app"), pin: hex.EncodeToString(pin), cache: t.TempDir()}
	if err := os.CopyFS(a.dir, os.DirFS(cleanDir)); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, a.dir, map[string]string{".github/workflows/rumblestrip.yml": "    uses: McReaper/rumblestrip-go/.github/workflows/rumblestrip-check.yml@" + a.pin + "\n"})
	gitIn(t, a.dir, "init", "-q")
	gitIn(t, a.dir, "add", "-A")
	gitIn(t, a.dir, "commit", "-q", "-m", "app")
	a.base = strings.TrimSpace(gitOutput(t, a.dir, "rev-parse", "HEAD"))
	installed := filepath.Join(a.cache, "rumblestrip", a.pin)
	writeFiles(t, installed, map[string]string{"rumblestrip": readFile(t, rumblestrip)})
	runIn(t, place{dir: installed}, "chmod", "+x", "rumblestrip")
	t.Cleanup(func() { a.removeContainers(t) })
	return a
}

// WHY: Rumblestrip's image of the pin, as the relay names it.
func (a imageApp) image() string {
	return "ghcr.io/mcreaper/rumblestrip:sha-" + a.pin
}

// WHY: what a call of the relay printed, and its exit code.
type relayed struct {
	what, out string
	code      int
}

func (r relayed) wants(t *testing.T, code int, words string) {
	t.Helper()
	if r.code != code || !strings.Contains(r.out, words) {
		t.Fatalf("%s ended with code %d, want %d and %q. What it printed follows.\n%s", r.what, r.code, code, words, r.out)
	}
}

// WHY: a call of the relay: where, given what, and its arguments.
type relayCall struct {
	dir, input string
	args       []string
}

// WHY: one of the plugin's hooks, as Claude Code runs it in the app.
func (a imageApp) hook(t *testing.T, kind, input string) relayed {
	t.Helper()
	return a.relay(t, relayCall{dir: a.dir, input: input, args: []string{"hook", kind}})
}

// WHY: guard, which the agent runs itself, in dir.
func (a imageApp) guard(t *testing.T, dir string) relayed {
	t.Helper()
	return a.relay(t, relayCall{dir: dir, args: []string{"guard", "--base", a.base}})
}

// WHY: the relay, with the cache that holds the pin's rumblestrip, and no
// App's secrets: no App acts here.
func (a imageApp) relay(t *testing.T, c relayCall) relayed {
	t.Helper()
	path, err := filepath.Abs("../plugin/bin/rumblestrip")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), path, c.args...)
	cmd.Dir, cmd.Stdin = c.dir, strings.NewReader(c.input)
	cmd.Env = append(os.Environ(), "XDG_CACHE_HOME="+a.cache, "RUMBLESTRIP_APP_CLIENT_ID=", "RUMBLESTRIP_APP_KEY=")
	out, err := cmd.CombinedOutput()
	r := relayed{what: "rumblestrip " + strings.Join(c.args, " ") + " in " + c.dir + ", given " + c.input, out: string(out)}
	if err != nil {
		if r.code = exitCode(err); r.code < 0 {
			t.Fatalf("%s: %v", r.what, err)
		}
	}
	return r
}

// WHY: until the pin's image is on the machine, a hook refuses and says
// how to set it up. Once it is, no App acts here: the hooks refuse, saying
// why, but on rumblestrip setup.
func (a imageApp) refusesUntilThePinsImageIsHere(t *testing.T) {
	t.Helper()
	goTest := `{"tool_name":"Bash","tool_input":{"command":"go test ./..."}}`
	a.hook(t, "pre-tool", goTest).wants(t, 2, "run rumblestrip setup, which pulls it")
	runIn(t, place{dir: a.dir}, "docker", "tag", ciImage, a.image())
	a.hook(t, "pre-tool", goTest).wants(t, 2, "The agent acts on GitHub as the App this repository names, and can't now")
	a.hook(t, "pre-tool", `{"tool_name":"Bash","tool_input":{"command":"rumblestrip setup"}}`).wants(t, 0, "")
}

// WHY: guard needs no App: it starts the checkout's container on the
// pin's image, and a finding comes back through docker exec with its code
// and its words. In a linked worktree, git in the container reads the main
// checkout's git directory, and the worktree's own .git stays as git wrote
// it.
func (a imageApp) guardsInThePinsImage(t *testing.T) {
	t.Helper()
	a.guard(t, a.dir).wants(t, 0, "")
	if images := a.containers(t, "{{.Image}}"); len(images) != 1 || images[0] != a.image() {
		t.Fatalf("guard's containers run %q, want one, on the pin's image, %s", images, a.image())
	}
	// WHY: the suppression is written in two parts, so that the guard
	// judging Rumblestrip reads none here.
	add := filepath.Join(a.dir, "internal", "notes", "internal", "add", "add.go")
	writeFiles(t, a.dir, map[string]string{"internal/notes/internal/add/add.go": readFile(t, add) + "//" + "nolint:all\n"})
	a.guard(t, a.dir).wants(t, 1, "bypass-suppression")
	gitIn(t, a.dir, "checkout", "-q", "--", ".")
	worktree := filepath.Join(t.TempDir(), "worktree")
	gitIn(t, a.dir, "worktree", "add", "-q", "-b", "worktree", worktree)
	host := readFile(t, filepath.Join(worktree, ".git"))
	a.guard(t, worktree).wants(t, 0, "")
	if got := readFile(t, filepath.Join(worktree, ".git")); got != host {
		t.Fatalf("guard in a linked worktree changed the worktree's .git from %q to %q", host, got)
	}
}

// WHY: a session's start in the checkout stops the worktree's container,
// which no check runs in, and its end stops the checkout's: no container
// of Rumblestrip's is left.
func (a imageApp) sessionStopsItsContainers(t *testing.T) {
	t.Helper()
	if got := a.containers(t, "{{.Names}}"); len(got) != 2 {
		t.Fatalf("after guard in the checkout and its worktree, containers %q run, want 2", got)
	}
	a.hook(t, "session-start", "{}").wants(t, 0, "can't now")
	if got := a.containers(t, "{{.Names}}"); len(got) != 1 {
		t.Fatalf("after a session's start, containers %q run, want 1: the checkout's", got)
	}
	a.hook(t, "session-end", `{"reason":"prompt_input_exit"}`).wants(t, 0, "")
	if got := a.containers(t, "{{.Names}}"); len(got) != 0 {
		t.Fatalf("after a session's end, containers %q run, want none", got)
	}
}

// WHY: the running containers of the pin, each named for it, as format
// prints them.
func (a imageApp) containers(t *testing.T, format string) []string {
	t.Helper()
	return strings.Fields(string(runIn(t, place{dir: a.dir}, "docker", "ps", "--filter", "name=-"+a.pin[:12], "--format", format)))
}

// WHY: a proof that stops early leaves nothing of its own on the machine:
// its containers, then its tag of the image. The test's context is done
// by then, and what fails to go is only logged: a proof that stopped
// before the tag has none to remove.
func (a imageApp) removeContainers(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	ids, err := exec.CommandContext(ctx, "docker", "ps", "--all", "--quiet", "--filter", "name=-"+a.pin[:12]).Output()
	if err == nil && len(strings.Fields(string(ids))) > 0 {
		err = exec.CommandContext(ctx, "docker", append([]string{"rm", "--force"}, strings.Fields(string(ids))...)...).Run()
	}
	if err != nil {
		t.Logf("the proof's containers: %v", err)
	}
	if err := exec.CommandContext(ctx, "docker", "image", "rm", a.image()).Run(); err != nil {
		t.Logf("the proof's tag %s: %v", a.image(), err)
	}
}
