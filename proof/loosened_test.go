package proof_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// WHY: the step's docker runs in the image's container: there go builds
// the rumblestrip built here, in the container's /tmp, which is the fake's
// own, and the rumblestrip built runs in the repository.
const loosenedFake = `docker() {
  echo "docker $*" >> "$LOG"
  shift 2
  case "$1" in
  go) cp "$RUMBLESTRIP" "$CONTAINER$4" ;;
  /tmp/*)
    built=$CONTAINER$1
    shift
    (cd "$WORK" && "$built" "$@") ;;
  *) return 1 ;;
  esac
}
`

// WHY: a pull request of Rumblestrip's: the files main holds, and those it
// changes and deletes.
type pullRequest struct {
	main, change map[string]string
	deleted      []string
}

// WHY: CI lists what a pull request loosens, on o/r's main: what the run's
// summary says, and its notices.
func listLoosened(t *testing.T, pr pullRequest) (summary, notices string) {
	t.Helper()
	work, container := t.TempDir(), t.TempDir()
	gitIn(t, work, "init", "-q")
	writeFiles(t, work, pr.main)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "-m", "main")
	gitIn(t, work, "update-ref", "refs/remotes/origin/main", "HEAD")
	for _, p := range pr.deleted {
		gitIn(t, work, "rm", "-q", "-r", p)
	}
	commitFile(t, work, pr.change)
	if err := os.MkdirAll(filepath.Join(container, "tmp"), 0o750); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "summary.md")
	step := stepRun(t, ciWorkflow, "List what the change loosens, for the owner")
	out, code, log := runStep(t, step.with(loosenedFake, github{}), "BASE=main", "RUMBLESTRIP="+built(t), "WORK="+work, "CONTAINER="+container, "GITHUB_STEP_SUMMARY="+file)
	want := "docker exec ci go build -o /tmp/rumblestrip ./cmd/rumblestrip\n" +
		"docker exec ci /tmp/rumblestrip loosened --base origin/main --github\n" +
		"docker exec ci /tmp/rumblestrip loosened --base origin/main --markdown\n"
	if code != 0 || log != want {
		t.Fatalf("the step: exit %d, want 0; it ran:\n%s\nwant:\n%s\n%s", code, log, want, out)
	}
	for line := range strings.Lines(out) {
		if strings.HasPrefix(line, "::") {
			notices += line
		}
	}
	return readFile(t, file), notices
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// WHY: Rumblestrip isn't merged as an app (ADR 12), so what judges every
// app merges once green. CI lists what a pull request loosens in it,
// against its base, for the owner to read: a case removed, a want removed
// or loosened, a check turned off, and a change to ci.yml. None fails it:
// Rumblestrip's own refactors move and rewrite wants.
func TestCIListsWhatAPullRequestLoosensWithoutFailing(t *testing.T) {
	parallel(t)
	main := map[string]string{
		".github/workflows/ci.yml": "name: ci\n",
		".rumblestrip/gates.json":  `{"off": {"mutate": "Few tests."}}` + "\n",
		"proof/cases/kept/want.txt": "!isolated\nguard/protected-gates .rumblestrip/gates.json:3 ^the `go-arch-lint` check turns off$\n" +
			"gofmt/format a.go:1 ^the file isn't formatted$\nvet/loop b.go:2 the loop variable\n",
		"proof/cases/gone/want.txt": "gitleaks/key key.txt:1 a key\n",
	}
	summary, notices := listLoosened(t, pullRequest{main, map[string]string{
		".github/workflows/ci.yml":  "name: ci\non: push\n",
		".rumblestrip/gates.json":   `{"off": {"mutate": "Few tests yet.", "sweep": "Old code."}}` + "\n",
		"proof/cases/kept/want.txt": "!isolated\nguard/protected-gates .rumblestrip/gates.json:4 ^the `go-arch-lint` check turns off$\ngofmt/format a.go:1 the file isn't formatted\n",
	}, []string{"proof/cases/gone"}})
	items := []string{
		"The workflow that judges every change to Rumblestrip, `.github/workflows/ci.yml`, changes: 1 line added and 0 lines removed.",
		"The `sweep` check turns off, because `Old code.`.",
		"The case `gone` is removed, with every finding it wanted.",
		"The case `kept` wants less at `gofmt/format a.go:1`: `the file isn't formatted` matches more than `^the file isn't formatted$`.",
		"The case `kept` no longer wants `vet/loop b.go:2 the loop variable`.",
	}
	want := "### What the change loosens\n\nEach of these may loosen what judges every app. None fails the check, since Rumblestrip's own changes move and rewrite wants. Read them before merging.\n\n- " +
		strings.Join(items, "\n- ") + "\n\n"
	if summary != want {
		t.Errorf("the run's summary:\n%s\nwant:\n%s", summary, want)
	}
	if want := "::notice title=For the owner to read::" + strings.Join(items, "\n::notice title=For the owner to read::") + "\n"; notices != want {
		t.Errorf("the notices:\n%s\nwant:\n%s", notices, want)
	}
	summary, notices = listLoosened(t, pullRequest{main: main, change: map[string]string{"README.md": "Rumblestrip.\n"}})
	if want := "### What the change loosens\n\nThe change removes or loosens no case or want, turns no check off, and leaves `ci.yml` as it was.\n\n"; summary != want || notices != "" {
		t.Errorf("a change that loosens nothing: the summary:\n%s\nwant:\n%s\nthe notices:\n%s", summary, want, notices)
	}
}
