package proof_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	rscheck "github.com/McReaper/rumblestrip-go/internal/check"
)

// WHY: CI runs each gate in a job of its own, which the checks list names
// for the owner; a gate rumblestrip check runs and CI lists under no job, or under
// another name, never runs on a pull request, or reads differently on the
// owner's page and in the log.
func TestCIRunsEachGateOfCheckInAJobOfItsOwn(t *testing.T) {
	parallel(t)
	got := plannedGateJobs(t, "false", "internal/notes/notes.go")
	out, code := runRumblestrip(t, t.TempDir(), "check", "--list", "--title", "ci: the title CI passes")
	if code != 0 {
		t.Fatalf("rumblestrip check --list: exit %d\n%s", code, out)
	}
	var want []rscheck.Gate
	for line := range strings.Lines(out) {
		id, title, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "\t")
		want = append(want, rscheck.Gate{ID: id, Title: title})
	}
	want = append(want, rscheck.Gate{ID: "mutate", Title: "Mutation"})
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("rumblestrip-check.yml's gate jobs (-rumblestrip check's +the workflow's):\n%s", diff)
	}
}

// WHY: on GitHub, a finding is read in two places: on its line, in the
// pull request's files, and in the run's summary, where the owner reads
// what each check is for, then what a failing one wants and whose the
// finding is to fix. The log keeps the agent's line.
func TestCheckAnnotatesEachFindingsLineAndWritesTheOwnersSummary(t *testing.T) {
	parallel(t)
	dir := changeOf(t, caseNamed(t, "m5-only-tests"))
	summaryDir := t.TempDir()
	out, code := runRumblestrip(t, dir, "check", "--base", "base", "--only", "sweep,go-arch-lint", "--github", "--summary", summaryDir)
	if code != 1 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	annotation := regexp.MustCompile(`(?m)^::error file=internal/[^,]+\.go,line=\d+,title=Sweep::\S+ is reached by tests only.*$`)
	if !annotation.MatchString(out) || !strings.Contains(out, "FAIL sweep\n") || !strings.Contains(out, "rumblestrip check: 1 gate fails: sweep\n") {
		t.Errorf("the log lacks the annotation or the agent's lines:\n%s", out)
	}
	for file, want := range map[string]string{
		"sweep.row":        "Sweep\tNo code only tests reach, no name exported for its own package, no log message written twice, no domain rule copied outside the domain.\n",
		"go-arch-lint.row": "Architecture\tEach module reaches the others through their contract only, and each program only wires them together.\n",
	} {
		if got := readFile(t, filepath.Join(summaryDir, file)); got != want {
			t.Errorf("%s = %q, want %q", file, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(summaryDir, "go-arch-lint.md")); err == nil {
		t.Error("a gate that passed has a section of the summary")
	}
	got, err := os.ReadFile(filepath.Join(summaryDir, "sweep.md"))
	if err != nil {
		t.Fatal(err)
	}
	row := regexp.MustCompile("(?m)^\\| `internal/[^`]+\\.go:\\d+` \\| \\S+ is reached by tests only.* \\|$")
	if want := "### ❌ Sweep\n\nIt wants: no code only tests reach, no name exported for its own package, no log message written twice, no domain rule copied outside the domain. It found 2 problems, for the agent to fix:\n\n| Where | What |\n| --- | --- |\n"; !strings.HasPrefix(string(got), want) {
		t.Errorf("the summary lacks %q:\n%s", want, got)
	}
	if !row.Match(got) {
		t.Errorf("the summary lacks the finding's row:\n%s", got)
	}
	sizeAndSpacedName(t)
}

// WHY: the size names no file, so its row reads its sentence at no place.
// A file whose name holds a space is annotated as any other.
func sizeAndSpacedName(t *testing.T) {
	t.Helper()
	dir := changeOf(t, caseNamed(t, "guard-size"))
	if err := os.WriteFile(filepath.Join(dir, "check all.sh"), []byte("#!/bin/sh\n# shellcheck disable=SC2086\necho $1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "a suppression in a file whose name holds a space")
	summaryDir := t.TempDir()
	out, _ := runRumblestrip(t, dir, "check", "--base", "base", "--pull-request", "--only", "guard", "--github", "--summary", summaryDir)
	if want := "::error file=check all.sh,line=2,title=Guard::a finding is fixed, not silenced: remove the suppression and fix what it hid\n"; !strings.Contains(out, want) {
		t.Errorf("the log lacks %q:\n%s", want, out)
	}
	size := regexp.MustCompile(`(?m)^\|  \| this change touches \d+ production lines, the limit is 400: split it into pull requests`)
	if got := readFile(t, filepath.Join(summaryDir, "guard.md")); !size.MatchString(got) {
		t.Errorf("the summary lacks the size's sentence:\n%s", got)
	}
}

// WHY: go test's own lines name a package and a test, not why it failed:
// the finding is the failing check's message, at its line, so the owner
// reads what broke and the annotation lands on it. A line outside the
// module, godog's, stays in the message. The line is the case's want's.
func TestCheckSaysWhichTestFailedWhereAndWhy(t *testing.T) {
	parallel(t)
	c := caseNamed(t, "m6-broken-program")
	wants := wantsOf("test/TestTheBuiltProgram", c)
	if len(wants) == 0 {
		t.Fatal("m6-broken-program wants no finding from the built program's test")
	}
	line := wants[0].line
	out, code := runRumblestrip(t, changeOf(t, c), "check", "--base", "base", "--only", "go-test", "--race=false", "--github")
	for _, want := range []*regexp.Regexp{
		regexp.MustCompile(fmt.Sprintf(`(?m)^  cmd/notes/smoke_test\.go:%d: TestTheBuiltProgramAnswersEveryToolAndCommandWithItsExample\S*: the program serves no tool`, line)),
		regexp.MustCompile(fmt.Sprintf(`(?m)^::error file=cmd/notes/smoke_test\.go,line=%d,title=Tests::TestTheBuiltProgramAnswersEveryToolAndCommandWithItsExample`, line)),
	} {
		if code != 1 || !want.MatchString(out) {
			t.Errorf("exit %d; the output lacks %s:\n%s", code, want, out)
		}
	}
	if strings.Contains(out, "  FAIL") || strings.Contains(out, "--- FAIL") {
		t.Errorf("go test's own lines are findings:\n%s", out)
	}
	if strings.Contains(out, "TestTheProgramDoesWhatTheSpecSays") {
		t.Errorf("Tests reports the spec's test, which Spec reports:\n%s", out)
	}
}

// WHY: the title becomes the commit's subject on the default branch and
// the line GitHub lists the pull request by.
func TestTheTitleGateWantsAShortConventionalCommit(t *testing.T) {
	parallel(t)
	dir := t.TempDir()
	for _, c := range []struct {
		title string
		code  int
		says  string
	}{
		{"feat(notes): a title shorter than 3 characters is refused", 0, "ok   title\n"},
		{"spec(notes): a title shorter than 3 characters is refused", 0, "ok   title\n"},
		{"fix!: the list starts at the newest note", 0, "ok   title\n"},
		{"Refuse short titles", 1, "title: the title is no conventional commit"},
		{"feat(notes): " + strings.Repeat("a", 60), 1, "title: the title has 73 characters, the limit is 72"},
	} {
		out, code := runRumblestrip(t, dir, "check", "--only", "title", "--title", c.title)
		if code != c.code || !strings.Contains(out, c.says) {
			t.Errorf("%q: exit %d, want %d and %q\n%s", c.title, code, c.code, c.says, out)
		}
	}
}

func TestCheckNamesTheGatesWhenAskedForOneItLacks(t *testing.T) {
	parallel(t)
	cmd := exec.CommandContext(t.Context(), built(t), "check", "--only", "lint")
	cmd.Dir = t.TempDir()
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), `no gate "lint"; the gates are golangci-lint-linux, rumblestrip-vet-linux,`) {
		t.Errorf("err %v\n%s", err, out)
	}
}

// WHY: a gate's job, the review sheet's, the check's and the merge's run
// in Rumblestrip's image for the commit the workflow runs at, as the
// agent's machine does: the same rumblestrip and tools, at the versions
// tools.txt pins, and nothing installed on the way.
func TestRumblestripsJobsRunInTheImageOfTheirCommit(t *testing.T) {
	parallel(t)
	data, err := os.ReadFile(checkWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"gate", "tools", "review", "check", "merge"} {
		job := jobOf(t, string(data), name)
		if !strings.Contains(job, "      image: ghcr.io/mcreaper/rumblestrip:sha-${{ needs.version.outputs.rumblestrip }}\n") {
			t.Errorf("the %s job runs in no image of the version job's commit:\n%s", name, job)
		}
		for _, install := range []string{"go install", "setup-go", "pip install", "Install-Module", "curl "} {
			if strings.Contains(job, install) {
				t.Errorf("the %s job installs something: %q", name, install)
			}
		}
	}
}

// WHY: GitHub runs a step that names no shell in sh inside a job's
// container, and in bash without pipefail on the runner: either way, a
// pipe whose first command fails goes on as if it passed. Each step of
// the check runs in bash with pipefail.
func TestEachStepOfTheCheckFailsWhenAPipeDoes(t *testing.T) {
	parallel(t)
	steps := regexp.MustCompile(`(?m)^      - name: (.+)\n((?:        .*\n|\n)*)`).FindAllStringSubmatch(readFile(t, checkWorkflow), -1)
	ran := 0
	for _, m := range steps {
		if !strings.Contains(m[2], "        run: |\n") {
			continue
		}
		ran++
		if shell := stepRun(t, checkWorkflow, m[1]).shell; shell != "bash" {
			t.Errorf("step %q runs in shell %q, not bash", m[1], shell)
		}
	}
	if ran == 0 {
		t.Error("rumblestrip-check.yml has no step that runs a script")
	}
}

func jobOf(t *testing.T, workflow, name string) string {
	t.Helper()
	_, job, ok := strings.Cut(workflow, "\n  "+name+":\n")
	if !ok {
		t.Fatalf("rumblestrip-check.yml has no %s job", name)
	}
	if next := regexp.MustCompile(`\n  [a-z-]+:\n`).FindStringIndex(job); next != nil {
		job = job[:next[0]]
	}
	return job
}

// WHY: the image's Go may be newer than the app's toolchain line, and
// govulncheck judges the standard library of the Go that runs: a gate runs
// the app's own.
func TestEachGateJudgesWithTheAppsOwnGo(t *testing.T) {
	parallel(t)
	step := stepRun(t, checkWorkflow, "Run the gate")
	fake := `go() { echo "$GOMOD_JSON"; }
rumblestrip() { echo "GOTOOLCHAIN=${GOTOOLCHAIN:-unset}" >> "$LOG"; }
`
	for json, want := range map[string]string{
		`{"Go":"1.26.0","Toolchain":"go1.26.11"}`: "GOTOOLCHAIN=go1.26.11",
		`{"Go":"1.26.0"}`:                         "GOTOOLCHAIN=unset",
	} {
		out, code, log := runStep(t, step.with(fake, fakeGitHub(t)), "GOMOD_JSON="+json, "GATE=docs", "BASE=main", "TITLE=t")
		if code != 0 || strings.TrimSpace(log) != want {
			t.Errorf("go.mod %s: exit %d, ran %q, want %q\n%s", json, code, strings.TrimSpace(log), want, out)
		}
	}
}

// WHY: the merge commit names the Rumblestrip that merged it, and the
// review sheet's job, which names it, posts the owner's approval. The
// image's rumblestrip names its own release, here with the module proxy
// down, in a shell that stops at a failure, as GitHub's does: the release
// is then the commit it was built from, short, and the log says why.
func TestTheReleaseIsNamedWhenTheModuleProxyIsDown(t *testing.T) {
	parallel(t)
	bin, commit := builtAtACommit(t)
	step := stepRun(t, checkWorkflow, "Which release is Rumblestrip?").with(builtRumblestrip, fakeGitHub(t))
	result := filepath.Join(t.TempDir(), "output")
	out, code, _ := runStep(t, step, "RUMBLESTRIP="+bin, "GOPROXY=http://127.0.0.1:9", "GITHUB_OUTPUT="+result)
	if got, want := strings.TrimSpace(readFile(t, result)), "release="+commit; code != 0 || len(commit) != 7 || got != want {
		t.Errorf("with the module proxy down: exit %d, %q, want %q\n%s", code, got, want, out)
	}
	if !strings.Contains(out, "the release is the commit, as its tag couldn't be read") || !strings.Contains(out, "127.0.0.1:9") {
		t.Errorf("the log doesn't say why the release is the commit:\n%s", out)
	}
}

// WHY: Go records the commit of a clean clone only: a worktree's .git is a
// file, and a change no commit holds makes the build +dirty. rumblestrip
// is built as the image builds it, from a clone of its sources with one
// commit, which it returns, short.
func builtAtACommit(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	for _, p := range []string{"cmd/rumblestrip", "internal"} {
		if err := os.CopyFS(filepath.Join(dir, p), os.DirFS(filepath.Join("..", p))); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"go.mod", "go.sum"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(readFile(t, filepath.Join("..", f))), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "rumblestrip")
	bin := filepath.Join(t.TempDir(), "rumblestrip")
	build := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-o", bin, "./cmd/rumblestrip")
	build.Dir, build.Env = dir, append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	commit, err := exec.CommandContext(t.Context(), "git", "-C", dir, "rev-parse", "--short=7", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return bin, strings.TrimSpace(string(commit))
}
