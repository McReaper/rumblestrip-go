package check_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/check"
	"github.com/McReaper/rumblestrip-go/internal/platform/finding"
	"github.com/google/go-cmp/cmp"
)

func found(subject string) finding.Finding {
	return finding.Finding{Rule: "rule", Criterion: "M1", File: "a.go", Line: 3, Subject: subject, Fix: "fix it"}
}

// WHY: the log says each gate's verdict, then what it found, what is the
// owner's to approve and what it skipped, then which gates fail.
func TestTheLogSaysEachGateThenWhichFail(t *testing.T) {
	results := []check.Result{
		{Gate: "lint", Findings: []finding.Finding{found("too long")}, Notes: []finding.Finding{found("a new power")}},
		{Gate: "vet", Err: errors.New("exit 2")},
		{Gate: "mutate", Off: "few tests yet"},
		{Gate: "docs", Remarks: []string{"a gate it can't read"}},
	}
	log, failing := check.Log(results)
	want := "FAIL lint\n" +
		"  a.go:3: rule: M1: too long: fix it\n" +
		"  for the owner to approve before merge: a.go:3: rule: M1: a new power: fix it\n" +
		"FAIL vet: could not run: exit 2\n" +
		"off  mutate: turned off by the owner: few tests yet\n" +
		"ok   docs\n" +
		"  note: a gate it can't read\n" +
		"rumblestrip check: 2 gates fail: lint, vet\n"
	if diff := cmp.Diff(want, log); diff != "" || !cmp.Equal(failing, []string{"lint", "vet"}) {
		t.Errorf("Log fails %v (-want +got):\n%s", failing, diff)
	}
	for n, last := range map[int]string{0: "rumblestrip check: every gate passes\n", 1: "rumblestrip check: 1 gate fails: lint\n"} {
		if log, _ := check.Log(results[:n]); !strings.HasSuffix(log, last) {
			t.Errorf("%d gates failing: the log ends %q, want %q", n, log, last)
		}
	}
}

// WHY: GitHub shows a finding on its line, the rule's code left out, a
// subtest's name in words and a long message cut in its middle; a finding
// with no line has no annotation, and a step shows ten at most.
func TestReportGitHubAnnotatesEachFindingsLine(t *testing.T) {
	long := "first " + strings.Repeat("word ", 100) + "last"
	fs := []finding.Finding{
		{Rule: "test", File: "notes/a_test.go", Line: 7, Subject: "TestAdd/an_empty_title: refused"},
		{Rule: "PSAvoidUsingWriteHost", File: "x.ps1", Line: 2, Subject: "use Write-Output"},
		{Rule: "rule", File: "notes", Line: finding.NoLine, Subject: "a package's"},
		{Rule: "rule", File: "b.go", Line: 1, Subject: long},
	}
	for range 10 {
		fs = append(fs, found("one of many"))
	}
	var out strings.Builder
	if err := check.ReportGitHub(&out, "", []check.Result{{Title: "Tests, all", Findings: fs}}); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	want := []string{
		"::error file=notes/a_test.go,line=7,title=Tests%2C all::TestAdd › an empty title: refused",
		"::error file=x.ps1,line=2,title=Tests%2C all::PSAvoidUsingWriteHost: use Write-Output",
	}
	if diff := cmp.Diff(want, lines[:2]); diff != "" || len(lines) != 10 {
		t.Errorf("%d annotations (-want +got):\n%s", len(lines), diff)
	}
	if cut := lines[2]; !strings.HasPrefix(cut, "::error file=b.go,line=1,title=Tests%2C all::first word") || !strings.Contains(cut, " word … word ") || !strings.HasSuffix(cut, " word last") || len([]rune(cut)) > 350 {
		t.Errorf("a long message, annotated: %q", cut)
	}
}

// WHY: each gate leaves its row of the run's summary, and a section when
// it fails or has something for the owner: what it wants and where it
// found what, or that it could not run, a row a finding up to fifty.
func TestReportGitHubLeavesEachGatesPartOfTheSummary(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "summary")
	var many []finding.Finding
	for range 52 {
		many = append(many, found("too | long"))
	}
	results := []check.Result{
		{ID: "lint", Title: "Lint", Purpose: "The code follows the rules.", Findings: many},
		{ID: "vet", Title: "Vet", Purpose: "No mistake.", Err: errors.New("exit\n2")},
		{ID: "guard", Title: "Guard", Purpose: "Nothing switched off.", Notes: []finding.Finding{found("a new power")}},
		{ID: "docs", Title: "Docs", Purpose: "Docs reread."},
	}
	if err := check.ReportGitHub(&strings.Builder{}, dir, results); err != nil {
		t.Fatal(err)
	}
	lint := read(t, dir, "lint.md")
	if !strings.HasPrefix(lint, "### ❌ Lint\n\nIt wants: the code follows the rules. It found 52 problems, for the agent to fix:\n\n| Where | What |\n| --- | --- |\n| `a.go:3` | too \\| long: fix it |\n") ||
		!strings.HasSuffix(lint, "\nAnd 2 more, in the job's log.\n\n") || strings.Count(lint, "| `a.go:3` |") != 50 {
		t.Errorf("lint's section:\n%s", lint)
	}
	for file, want := range map[string]string{
		"lint.row":  "Lint\tThe code follows the rules.\n",
		"vet.md":    "### ❌ Vet\n\nIt could not run: `exit 2`. That is Rumblestrip's or the runner's fault, not the change's: re-run the job.\n\n",
		"guard.md":  "### ✅ Guard\n\nNothing switched off.\n\n1 change is yours to approve: Rumblestrip's comment on the pull request lists them.\n\n",
		"docs.row":  "Docs\tDocs reread.\n",
		"guard.row": "Guard\tNothing switched off.\n",
	} {
		if got := read(t, dir, file); got != want {
			t.Errorf("%s = %q, want %q", file, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "docs.md")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a gate that passes with nothing for the owner has a section: %v", err)
	}
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
