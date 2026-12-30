package proof_test

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

var livedLine = regexp.MustCompile(`^([^:]+):(\d+): lived: [^:]+: (.*)$`)

func mutateFindings(t *testing.T, out string) []finding {
	t.Helper()
	var findings []finding
	for line := range strings.Lines(out) {
		m := livedLine.FindStringSubmatch(strings.TrimRight(line, "\r\n"))
		if m == nil {
			continue
		}
		findings = append(findings, finding{tool: "mutesting/lived", file: m[1], line: atoi(t, m[2]), text: m[3]})
	}
	return findings
}

// WHY: mutation is too slow for every package on every change; rumblestrip mutate
// scores only the lines a change touched, so a weak test of new code fails
// the change while old code's survivors don't.
// WHY: on GitHub the owner reads mutation like the other checks: each
// change the tests missed, at its line, in the run's summary.
func TestMutateWritesItsLinesAndItsSectionOfTheSummary(t *testing.T) {
	parallel(t)
	summaryDir := t.TempDir()
	out, code := runRumblestrip(t, changeOf(t, caseNamed(t, "m6-weak-test")), "mutate", "--base", "base", "--github", "--summary", summaryDir)
	if code != 1 || !regexp.MustCompile(`(?m)^::error file=[^,]+\.go,line=\d+,title=Mutation::the tests still pass when a change `).MatchString(out) {
		t.Errorf("exit %d; no annotation of a lived mutant:\n%s", code, out)
	}
	if got := readFile(t, filepath.Join(summaryDir, "mutate.row")); got != "Mutation\tThe tests catch the changes made to the lines the pull request added: 80% of them at least.\n" {
		t.Errorf("mutate.row = %q", got)
	}
	section := readFile(t, filepath.Join(summaryDir, "mutate.md"))
	if !strings.HasPrefix(section, "### ❌ Mutation\n\nIt wants: the tests catch the changes made to the lines the pull request added: 80% of them at least. Problems found, for the agent to fix: 3.") ||
		!strings.Contains(section, "| the tests still pass when a change ") {
		t.Errorf("mutate.md:\n%s", section)
	}
}

func TestMutateFailsAChangeItsTestsDontPin(t *testing.T) {
	parallel(t)
	c := caseNamed(t, "m6-weak-test")
	out, code := runRumblestrip(t, changeOf(t, c), "mutate", "--base", "base")
	if code != 1 || !strings.Contains(out, "killed 4 of the 7 mutants") {
		t.Errorf("a weak test: exit %d\n%s", code, out)
	}
	check(t, wantsOf("mutesting/", c), mutateFindings(t, out))
	out, code = runRumblestrip(t, changeOf(t, trialCase{name: "no change"}), "mutate", "--base", "base")
	if code != 0 || !strings.Contains(out, "killed 0 of the 0 mutants") {
		t.Errorf("no change: exit %d\n%s", code, out)
	}
	out, code = runRumblestrip(t, changeOf(t, c), "mutate", "--base", "base", "--min", "0.5")
	if code != 0 {
		t.Errorf("a weak test under a lower bar: exit %d\n%s", code, out)
	}
}

// WHY: go-mutesting counts a failing go test as a kill. A test that passes
// in the tree and fails on the copy, here for a fixture git ignores, would
// kill every mutant, and the weak test would pass with a perfect score.
func TestMutateFailsWhenTheTestsFailOnTheCopy(t *testing.T) {
	parallel(t)
	dir := changeOf(t, caseNamed(t, "m6-weak-test"))
	pkg := "internal/notes/internal/m6case/"
	commitFile(t, dir, map[string]string{
		pkg + ".gitignore": "rates.txt\n",
		pkg + "rates.txt":  "10\n",
		pkg + "rates_test.go": "package m6case_test\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n" +
			"func TestTheRatesAreThere(t *testing.T) {\n\tif _, err := os.ReadFile(\"rates.txt\"); err != nil {\n\t\tt.Fatal(err)\n\t}\n}\n",
	})
	out, code := runRumblestrip(t, dir, "mutate", "--base", "base")
	if code != 1 || !strings.Contains(out, "the tests fail on the copy before any mutant") || !strings.Contains(out, "rates.txt") {
		t.Errorf("tests red on the copy: exit %d\n%s", code, out)
	}
}

// WHY: go test fails on a package whose every Go file a build constraint
// excludes, one only for another system: mutation leaves it out, says so,
// and still mutates the rest of the change.
func TestMutateLeavesOutAPackageBuiltOnlyForAnotherSystem(t *testing.T) {
	parallel(t)
	other := "windows"
	if runtime.GOOS == "windows" {
		other = "linux"
	}
	dir := changeOf(t, caseNamed(t, "m6-weak-test"))
	pkg := "internal/notes/internal/m6other"
	if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(pkg)), 0o750); err != nil {
		t.Fatal(err)
	}
	commitFile(t, dir, map[string]string{pkg + "/name_" + other + ".go": "package m6other\n\nfunc Name() string {\n\treturn \"" + other + "\"\n}\n"})
	out, code := runRumblestrip(t, dir, "mutate", "--base", "base")
	if code != 1 || !strings.Contains(out, "killed 4 of the 7 mutants") ||
		!strings.Contains(out, "rumblestrip mutate: ./"+pkg+" not mutated: none of its Go files builds on "+runtime.GOOS+"\n") {
		t.Errorf("a package for %s: exit %d\n%s", other, code, out)
	}
}
