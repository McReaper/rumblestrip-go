package proof_test

import (
	"os"
	"strings"
	"testing"
)

// WHY: a tool cases name proves a rule only where an app runs it: in a
// gate of rumblestrip check or a job of its CI. And only on a system where
// the proof can run it. A tool's jobs are the gates its proof runs, so
// they can't name one the proof doesn't.
type caseTool struct {
	jobs []string
	here bool
}

func caseTools(t *testing.T) map[string]caseTool {
	t.Helper()
	jobs := map[string]caseTool{
		reviewTool:   {[]string{"review"}, true},
		"mutesting/": {[]string{"mutate"}, true},
	}
	for _, tl := range tools {
		jobs[tl.prefix] = caseTool{gatesNamed(t, tl.gate), tl.here}
	}
	return jobs
}

// WHY: a case whose tool has no runner would have its findings silently
// unchecked; every tool a want.txt names must have one on this system.
func TestEveryCaseToolHasARunner(t *testing.T) {
	parallel(t)
	tools := caseTools(t)
	for _, c := range loadCases(t) {
		for _, w := range c.wants {
			prefix, _, _ := strings.Cut(w.tool, "/")
			if tl, known := tools[prefix+"/"]; !known || (!tl.here && prefix != "race") {
				t.Errorf("case %s: no runner proves %s", c.name, w.tool)
			}
		}
	}
	if !raceRunner {
		t.Log("the race detector's cases are proven on Linux CI only")
	}
}

// WHY: a case proves a rule only if an app runs the tool that reports it.
// A tool the proof runs and no gate does proves nothing about an app.
func TestEveryCaseToolRunsInAnAppsCI(t *testing.T) {
	parallel(t)
	data, err := os.ReadFile(checkWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	jobs := map[string]bool{"review": strings.Contains(string(data), "\n  review:\n")}
	for _, g := range plannedGateJobs(t, "false", "internal/notes/notes.go") {
		jobs[g.ID] = true
	}
	for prefix, tl := range caseTools(t) {
		for _, job := range tl.jobs {
			if !jobs[job] {
				t.Errorf("%s: no job of rumblestrip-check.yml runs %s", prefix, job)
			}
		}
	}
}
