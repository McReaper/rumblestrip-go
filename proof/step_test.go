package proof_test

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// WHY: a workflow's step as GitHub runs it: its run block, in its shell,
// and its env, the job's and the workflow's under the step's own, each
// name with its value as the workflow writes it. The fakes run before it,
// in the same shell, and gh answers as GitHub would.
type workflowStep struct {
	name, script, shell, fake string
	env                       map[string]string
	gh                        github
	workspace                 string
}

// WHY: the workflows are read as they're written, two spaces a level: a
// step's keys sit two spaces past its dash, a job's at four, the
// workflow's at none.
func stepRun(t *testing.T, path, name string) workflowStep {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	workflow := string(data)
	if defaults.MatchString(workflow) {
		t.Fatalf("%s sets defaults:, which stepRun doesn't read", path)
	}
	before, rest, ok := strings.Cut(workflow, "- name: "+name+"\n")
	if !ok {
		t.Fatalf("%s has no step %q", path, name)
	}
	keys := before[strings.LastIndex(before, "\n")+1:] + "  "
	block := indented(rest, keys)
	script, ok := nested(block, keys+"run: |")
	if !ok {
		t.Fatalf("step %q of %s has no run block", name, path)
	}
	s := workflowStep{name: name, script: script, shell: field(block, keys+"shell: "), env: envOf(workflow, "")}
	if headers := jobHeader.FindAllStringIndex(before, -1); len(headers) > 0 {
		maps.Copy(s.env, envOf(before[headers[len(headers)-1][0]:], "    "))
	}
	maps.Copy(s.env, envOf(block, keys))
	return s
}

var defaults = regexp.MustCompile(`(?m)^ *defaults:`)

var jobHeader = regexp.MustCompile(`(?m)^  [a-z][a-z0-9_-]*:\n`)

// WHY: text's lines up to the first, blank lines aside, not indented by
// indent: a YAML block.
func indented(text, indent string) string {
	var b strings.Builder
	for line := range strings.Lines(text) {
		if strings.TrimSpace(line) != "" && !strings.HasPrefix(line, indent) {
			break
		}
		b.WriteString(line)
	}
	return b.String()
}

// WHY: the block under key, a line of block, less its indent.
func nested(block, key string) (string, bool) {
	_, rest, ok := strings.Cut("\n"+block, "\n"+key+"\n")
	if !ok {
		return "", false
	}
	indent := key[:len(key)-len(strings.TrimLeft(key, " "))] + "  "
	var b strings.Builder
	for line := range strings.Lines(indented(rest, indent)) {
		b.WriteString(strings.TrimPrefix(line, indent))
	}
	return b.String(), true
}

// WHY: the value of a line of block that starts with key, or none.
func field(block, key string) string {
	_, rest, ok := strings.Cut("\n"+block, "\n"+key)
	if !ok {
		return ""
	}
	value, _, _ := strings.Cut(rest, "\n")
	return strings.TrimSpace(value)
}

// WHY: the env text sets at indent, NAME: value under env:.
func envOf(text, indent string) map[string]string {
	env := map[string]string{}
	block, _ := nested(text, indent+"env:")
	for line := range strings.Lines(block) {
		if m := envLine.FindStringSubmatch(line); m != nil {
			env[m[1]] = m[2]
		}
	}
	return env
}

var envLine = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*): (.*)\n?$`)

// WHY: the step's rumblestrip is the one the proofs built, which the
// proof gives as RUMBLESTRIP, as a step's is its image's.
const builtRumblestrip = `rumblestrip() { "$RUMBLESTRIP" "$@"; }` + "\n"

// WHY: the fakes the step calls, defined before it, and GitHub as its gh
// answers it.
func (s workflowStep) with(fake string, gh github) workflowStep {
	s.fake, s.gh = fake, gh
	return s
}

// WHY: GitHub runs a step in the job's workspace, where its checkout is.
func (s workflowStep) in(workspace string) workflowStep {
	s.workspace = workspace
	return s
}

// WHY: each name the step's env declares, with the value event holds for
// each expression it reads; it stops on one event lacks.
func (s workflowStep) from(t *testing.T, event map[string]string) []string {
	t.Helper()
	var env []string
	for _, name := range slices.Sorted(maps.Keys(s.env)) {
		value := expression.ReplaceAllStringFunc(s.env[name], func(e string) string {
			v, ok := event[expression.FindStringSubmatch(e)[1]]
			if !ok {
				t.Fatalf("step %q reads %s, which the event lacks", s.name, e)
			}
			return v
		})
		env = append(env, name+"="+value)
	}
	return env
}

var expression = regexp.MustCompile(`\$\{\{ *(.+?) *\}\}`)

// WHY: GitHub runs a step that names no shell under bash -e, and each
// shell it names by its own command.
func (s workflowStep) command(t *testing.T, script string) []string {
	t.Helper()
	command, ok := map[string][]string{
		"":     {"bash", "-e"},
		"bash": {"bash", "--noprofile", "--norc", "-eo", "pipefail"},
		"sh":   {"sh", "-e"},
	}[s.shell]
	if !ok {
		t.Fatalf("step %q runs in shell %q, which no proof runs", s.name, s.shell)
	}
	return append(command, script)
}

// WHY: the step runs with what GitHub gives every step, PATH, HOME and
// its own GITHUB_ and RUNNER_ variables, and with its env: a name it
// declares has the value env gives it, or the one its expressions take
// on a pull request of o/r, or none. A name env gives that the step
// doesn't declare is a fake's, which the step must never read: so a step
// that forgets to declare one fails as it would on GitHub. It returns
// what the step printed, its exit code, and the calls the fakes logged.
func runStep(t *testing.T, s workflowStep, env ...string) (string, int, string) {
	t.Helper()
	dir := t.TempDir()
	path, log := filepath.Join(dir, "step.sh"), filepath.Join(dir, "log")
	if err := os.WriteFile(path, []byte(s.fake+s.script), 0o600); err != nil {
		t.Fatal(err)
	}
	if s.gh.dir == "" {
		s.gh = fakeGitHub(t)
	}
	vars := map[string]string{
		"PATH": filepath.Join(s.gh.dir, "bin") + string(os.PathListSeparator) + os.Getenv("PATH"), "HOME": os.Getenv("HOME"), "LOG": log,
		"GITHUB_ACTIONS": "true", "GITHUB_REPOSITORY": "o/r", "GITHUB_OUTPUT": filepath.Join(dir, "output"),
		"GITHUB_STEP_SUMMARY": filepath.Join(dir, "summary.md"), "RUNNER_TEMP": t.TempDir(),
	}
	for name, value := range s.env {
		vars[name] = onPullRequest(value)
	}
	for _, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		vars[name] = value
	}
	s.readsNoFakes(t, vars)
	command := s.command(t, path)
	cmd := exec.CommandContext(t.Context(), command[0], command[1:]...)
	cmd.Dir = s.workspace
	for name, value := range vars {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	out, err := cmd.CombinedOutput()
	code := 0
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(log)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if unanswered, err := os.ReadFile(filepath.Join(s.gh.dir, "unanswered")); err == nil {
		t.Fatalf("step %q made calls the fake gh doesn't answer: route them:\n%s\n%s", s.name, unanswered, out)
	}
	return string(out), code, string(data)
}

// WHY: the value an env's expressions take on a pull request of o/r, as
// its default token sees it: the repository, a token, and nothing a proof
// doesn't give.
func onPullRequest(value string) string {
	return expression.ReplaceAllStringFunc(value, func(e string) string {
		switch expression.FindStringSubmatch(e)[1] {
		case "github.repository":
			return "o/r"
		case "github.token":
			return "x"
		}
		return ""
	})
}

// WHY: GitHub gives a step only PATH, HOME, its own variables and the
// step's env: any other name is a fake's, and a step reading it would
// read nothing on GitHub.
func (s workflowStep) readsNoFakes(t *testing.T, vars map[string]string) {
	t.Helper()
	for name := range vars {
		_, declared := s.env[name]
		if declared || name == "PATH" || name == "HOME" || strings.HasPrefix(name, "GITHUB_") || strings.HasPrefix(name, "RUNNER_") {
			continue
		}
		if regexp.MustCompile(`(^|[^A-Za-z0-9_])` + regexp.QuoteMeta(name) + `($|[^A-Za-z0-9_])`).MatchString(s.script) {
			t.Fatalf("step %q reads %s, which its env doesn't declare: declare it, or name the fake's variable otherwise", s.name, name)
		}
	}
}

// WHY: GitHub as the gh on a step's PATH answers it. A call asks for
// "METHOD path", followed by " version" when it names an API version: the
// first route whose shell pattern matches answers, its answers in turn,
// the last again, through jq as gh's --jq runs it, which prints null as an
// empty line and anything else but a string on one line. An answer of
// httpError's fails the call as gh does, and so does a call no route
// answers, which fails the proof too: a proof routes every call its step
// makes. gh's other commands answer nothing, and fail the proof when they
// ask for an answer. Each call is logged in $LOG, and each field it sends
// is kept, for field: a -f field, or a key of the JSON object --input
// sends.
type github struct{ dir string }

// WHY: a call's shell pattern, and its answers in turn.
type route struct {
	call    string
	answers []string
}

func fakeGitHub(t *testing.T, routes ...route) github {
	t.Helper()
	g := github{t.TempDir()}
	var index strings.Builder
	for i, r := range routes {
		fmt.Fprintf(&index, "%s\t%d\t%d\n", r.call, i, len(r.answers))
		for k, answer := range r.answers {
			g.write(t, fmt.Sprintf("%d.%d", i, k+1), answer)
		}
	}
	g.write(t, "routes", index.String())
	if err := os.Mkdir(filepath.Join(g.dir, "bin"), 0o750); err != nil {
		t.Fatal(err)
	}
	g.write(t, filepath.Join("bin", "gh"), fakeGH)
	runIn(t, place{dir: filepath.Join(g.dir, "bin")}, "chmod", "+x", "gh")
	return g
}

func (g github) write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(g.dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// WHY: the last value a call sent in its field name, as gh's -f sends it,
// or as a key of the JSON --input sends: a string as it is, any other
// value as JSON.
func (g github) field(t *testing.T, name string) string {
	t.Helper()
	return readFile(t, filepath.Join(g.dir, "field-"+name))
}

// WHY: an answer GitHub gives with an HTTP error.
func httpError(code int, text string) string {
	return fmt.Sprintf("HTTP %d %s\n", code, text)
}

const fakeGH = `#!/bin/sh
data=${0%/bin/gh}
echo "gh $*" >> "$LOG"
unanswered() {
  echo "$1" >> "$data/unanswered"
  echo "gh: $1" >&2
  exit 1
}
if [ "${1:-}" != api ]; then
  for a in "$@"; do
    case $a in -q | --jq | --jq=* | --json | --json=* | --template | --template=*) unanswered "no answer to gh $*" ;; esac
  done
  exit 0
fi
shift
method= version= filter= path= include= fields=
while [ $# -gt 0 ]; do
  case $1 in
  -q | --jq) filter=$2; shift ;;
  -X | --method) method=$2; shift ;;
  -H | --header)
    case $2 in "X-GitHub-Api-Version: "*) version=" ${2#*: }" ;; esac
    shift ;;
  -f | -F | --field | --raw-field)
    fields=1
    printf '%s' "${2#*=}" > "$data/field-${2%%=*}"
    shift ;;
  --input)
    fields=1
    for key in $(jq -r 'keys[]' "$2"); do
      jq -j --arg key "$key" '.[$key] | if type == "string" then . else tojson end' "$2" > "$data/field-$key"
    done
    shift ;;
  -i | --include) include=1 ;;
  --paginate) ;;
  *) path=$1 ;;
  esac
  shift
done
if [ -z "$method" ]; then
  method=GET
  [ -z "$fields" ] || method=POST
fi
call="$method $path$version"
while IFS='	' read -r pattern route count; do
  case $call in
  $pattern)
    n=$(($(cat "$data/$route.calls" 2> /dev/null || echo 0) + 1))
    echo "$n" > "$data/$route.calls"
    [ "$n" -le "$count" ] || n=$count
    answer=$data/$route.$n
    proto=
    read -r proto code text < "$answer" || true
    if [ "$proto" = HTTP ]; then
      [ -z "$include" ] || printf 'HTTP/2.0 %s %s\n\n{"message":"%s"}\n' "$code" "$text" "$text"
      echo "gh: $text (HTTP $code)" >&2
      exit 1
    fi
    [ -z "$include" ] || printf 'HTTP/2.0 200 OK\n\n'
    [ -n "$filter" ] || exec cat "$answer"
    exec jq -r -c "($filter) | if . == null then \"\" else . end" "$answer" ;;
  esac
done < "$data/routes"
unanswered "no route answers $call"
`

// WHY: the harness itself: a step reads only what its env declares and
// what GitHub gives every step, whatever the proof's own process has, so
// a step that forgets to declare a variable fails as on GitHub. It runs
// under bash -e, as GitHub runs a step that names no shell. Its gh runs
// the step's --jq filter through jq on the JSON a route answers, and keeps
// a call nothing answers, which a step could take for GitHub's 404.
func TestAStepReadsOnlyWhatItsEnvDeclaresUnderBash(t *testing.T) {
	path := filepath.Join(t.TempDir(), "workflow.yml")
	workflow := "on: push\njobs:\n  j:\n    runs-on: ubuntu-24.04\n    env:\n      JOB: the job's\n    steps:\n" +
		"      - name: Read\n        env:\n          REPO: ${{ github.repository }}\n          PR: ${{ github.event.pull_request.number }}\n        run: |\n" +
		"          set -u\n          [[ $REPO == o/r ]]\n          echo \"$JOB $REPO $PR $GITHUB_REPOSITORY $(gh api \"repos/$REPO/pulls/$PR\" --jq .title)\"\n          echo \"$HEAD\"\n" +
		"      - name: Fail\n        run: |\n          false\n          echo after\n"
	if err := os.WriteFile(path, []byte(workflow), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HEAD", "h1")
	gh := fakeGitHub(t, route{"GET repos/o/r/pulls/7", []string{`{"number": 7, "title": "feat: a title"}`}})
	out, code, log := runStep(t, stepRun(t, path, "Read").with("", gh), "PR=7")
	if want := "the job's o/r 7 o/r feat: a title\n"; code == 0 || !strings.HasPrefix(out, want) || !strings.Contains(out, "HEAD: unbound variable") {
		t.Errorf("a step reading HEAD, which its env doesn't declare: exit %d, want it to fail after printing %q:\n%s", code, want, out)
	}
	if !strings.Contains(log, "gh api repos/o/r/pulls/7 --jq .title\n") {
		t.Errorf("the step's gh logged:\n%s", log)
	}
	if out, code, _ := runStep(t, stepRun(t, path, "Fail")); code != 1 || strings.Contains(out, "after") {
		t.Errorf("a step whose command fails: exit %d, want 1, before the next command:\n%s", code, out)
	}
	for _, args := range [][]string{{"api", "repos/o/r/pulls/8", "--jq", ".title"}, {"pr", "view", "8", "--json", "title"}} {
		cmd := exec.CommandContext(t.Context(), filepath.Join(gh.dir, "bin", "gh"), args...)
		cmd.Env = []string{"LOG=" + filepath.Join(t.TempDir(), "log"), "PATH=" + os.Getenv("PATH")}
		if out, err := cmd.CombinedOutput(); exitCode(err) != 1 || strings.Contains(string(out), "HTTP") {
			t.Errorf("gh %v, which nothing answers: %v, want exit 1, and no HTTP status a step could take for GitHub's:\n%s", args, err, out)
		}
	}
	if got := readFile(t, filepath.Join(gh.dir, "unanswered")); strings.Count(got, "\n") != 2 {
		t.Errorf("the calls nothing answers, for runStep to fail on:\n%s", got)
	}
}
