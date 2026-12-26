package proof_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const specTool = "spec/"

// WHY: the owner approves scenarios, not the steps that run them; a step
// that passes whatever it is told to expect would make the approval a
// sentence no program honours.
func TestSpecReportsEveryCase(t *testing.T) {
	for _, c := range loadCases(t) {
		if !c.uses(specTool) {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			check(t, wantsOf(specTool, c), findingsOf(t, specTool, changeOf(t, c)))
		})
	}
	t.Run("template", func(t *testing.T) {
		check(t, wantsOf(specTool), findingsOf(t, specTool, changeOf(t)))
	})
}

// WHY: steps that don't compile are the change's to fix: the spec reports
// the compiler's error at its line, as a finding the agent fixes, never as
// a gate that could not run, which reads as Rumblestrip's fault.
func TestSpecReportsStepsThatDontCompileAsTheChanges(t *testing.T) {
	dir := changeOf(t, trialCase{name: "no change"})
	steps := filepath.Join(dir, "features", "notes_test.go")
	data, err := os.ReadFile(steps)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(steps, append(data, []byte("\nfunc broken() string { return \"unterminated }\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	var built []finding
	for _, f := range findingsOf(t, specTool, dir) {
		if f.tool == specTool+"spec-build" {
			built = append(built, f)
		}
	}
	if len(built) == 0 || built[0].file != "features/notes_test.go" || built[0].line == 0 || !strings.Contains(built[0].text, "the spec's steps don't compile") {
		t.Errorf("findings %+v, want spec-build at features/notes_test.go", built)
	}
}
