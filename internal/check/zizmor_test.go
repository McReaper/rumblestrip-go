package check_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/check"
	"github.com/google/go-cmp/cmp"
)

// WHY: the fake zizmor writes its arguments to FAKE_ZIZMOR_ARGV, prints
// FAKE_ZIZMOR_OUT, its log on stderr, and exits FAKE_ZIZMOR_CODE, as zizmor
// does by its worst finding's severity. chmod makes it executable, as the
// proofs' fake gh is: gosec holds Go's own file modes to 0600.
const fakeZizmor = `#!/bin/sh
echo "$@" > "$FAKE_ZIZMOR_ARGV"
printf '%s' "$FAKE_ZIZMOR_OUT"
echo " INFO zizmor: completed" >&2
exit "$FAKE_ZIZMOR_CODE"
`

func fakeZizmorSays(t *testing.T, out string, code int) {
	t.Helper()
	bin := t.TempDir()
	path := filepath.Join(bin, "zizmor")
	if err := os.WriteFile(path, []byte(fakeZizmor), 0o600); err != nil {
		t.Fatal(err)
	}
	if msg, err := exec.CommandContext(t.Context(), "chmod", "u+x", path).CombinedOutput(); err != nil {
		t.Fatalf("chmod: %v\n%s", err, msg)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_ZIZMOR_OUT", out)
	t.Setenv("FAKE_ZIZMOR_CODE", strconv.Itoa(code))
	t.Setenv("FAKE_ZIZMOR_ARGV", filepath.Join(bin, "argv"))
}

func zizmorResult(t *testing.T, files map[string]string) check.Result {
	t.Helper()
	dir := t.TempDir()
	writeTree(t, dir, files)
	if msg, err := exec.CommandContext(t.Context(), "git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, msg)
	}
	rs, err := check.Run(t.Context(), check.Options{Dir: dir, Only: []string{"zizmor"}})
	if err != nil || len(rs) != 1 {
		t.Fatalf("Run = %+v, %v; want the zizmor gate's result", rs, err)
	}
	return rs[0]
}

func workflow() map[string]string {
	return map[string]string{".github/workflows/ci.yml": "on: push\n"}
}

// WHY: zizmor writes each finding as a GitHub annotation; the gate reads
// back its file, line and audit, and what it says after the place it
// repeats, each finding once, in order. A line of another shape is none.
// zizmor reads no config and heeds no ignore comment: either could silence
// an audit.
func TestTheZizmorGateReadsEachAnnotation(t *testing.T) {
	fakeZizmorSays(t, ""+
		"::error file=.github/workflows/ci.yml,line=7,title=template-injection::ci.yml:7: code injection via template expansion: may expand into attacker-controllable code\n"+
		"::warning file=.github/workflows/ci.yml,line=3,title=excessive-permissions::ci.yml:3: overly broad permissions: default permissions used\n"+
		"::warning file=.github/workflows/ci.yml,line=3,title=excessive-permissions::ci.yml:3: overly broad permissions: default permissions used\n"+
		"::notice title=summary::no file, no line\n", 14)
	r := zizmorResult(t, workflow())
	want := []string{
		".github/workflows/ci.yml:3: excessive-permissions: overly broad permissions: default permissions used",
		".github/workflows/ci.yml:7: template-injection: code injection via template expansion: may expand into attacker-controllable code",
	}
	if diff := cmp.Diff(want, lines(r.Findings)); r.Err != nil || diff != "" {
		t.Errorf("zizmor gate = %v (-want +got):\n%s", r.Err, diff)
	}
	argv, err := os.ReadFile(os.Getenv("FAKE_ZIZMOR_ARGV"))
	if want := "--offline --no-config --no-ignores --format github .github/workflows/ci.yml\n"; err != nil || string(argv) != want {
		t.Errorf("zizmor ran with %q, %v; want %q", argv, err, want)
	}
}

// WHY: zizmor exits 0 when it finds nothing, 11 to 14 when it finds
// something, and any other code when it couldn't run, which fails the gate
// rather than passing it.
func TestTheZizmorGateFailsWhenZizmorCantRun(t *testing.T) {
	fakeZizmorSays(t, "", 0)
	if r := zizmorResult(t, workflow()); r.Failed() {
		t.Errorf("zizmor finds nothing: the gate fails, %v %v", r.Err, r.Findings)
	}
	fakeZizmorSays(t, "", 2)
	if r := zizmorResult(t, workflow()); r.Err == nil || r.Err.Error() != "exit 2: INFO zizmor: completed" {
		t.Errorf("zizmor exits 2: the gate's error is %v, want it to say how zizmor exited", r.Err)
	}
}

// WHY: a repository with no workflow has nothing for zizmor to read.
func TestTheZizmorGateRunsNothingWithoutAWorkflow(t *testing.T) {
	fakeZizmorSays(t, "", 2)
	if r := zizmorResult(t, map[string]string{"README.md": "# app\n", ".github/dependabot.yml": "version: 2\n"}); r.Failed() {
		t.Errorf("no workflow: the gate fails, %v %v", r.Err, r.Findings)
	}
}
