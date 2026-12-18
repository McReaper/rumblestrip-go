package proof_test

import (
	"path/filepath"
	"strings"
	"testing"
)

// WHY: a library's exported API is a contract (E5): apidiff compares the
// clean trial's, the base, with the change's, and reports what breaks callers.
func apidiffFindings(t *testing.T, dir string) []finding {
	t.Helper()
	var findings []finding
	for pkg := range strings.FieldsSeq(string(runIn(t, place{dir: cleanDir}, "go", "list", "./pkg/..."))) {
		base := filepath.Join(t.TempDir(), "base.export")
		runIn(t, place{dir: cleanDir}, "apidiff", "-w", base, pkg)
		out := runIn(t, place{dir: dir}, "apidiff", "-incompatible", base, pkg)
		for line := range strings.Lines(string(out)) {
			if change, ok := strings.CutPrefix(strings.TrimSpace(line), "- "); ok {
				file := strings.TrimPrefix(pkg, "github.com/McReaper/rumblestrip-go/template/")
				findings = append(findings, finding{tool: "apidiff/incompatible", file: file, line: 0, text: change})
			}
		}
	}
	return findings
}

func TestApidiffFindsNothingInTheCleanTrial(t *testing.T) {
	check(t, wantsOf("apidiff/"), apidiffFindings(t, cleanDir))
}

func TestApidiffReportsEveryCase(t *testing.T) {
	proveCases(t, "apidiff/", apidiffFindings)
}
