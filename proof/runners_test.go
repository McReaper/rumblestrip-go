package proof_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// WHY: a tool cases name proves a rule only where an app runs it, in a
// gate of rumblestrip check or a job of its CI; and only on a system where
// the proof can run it.
type caseTool struct {
	gate string
	here bool
}

func caseTools() map[string]caseTool {
	tools := map[string]caseTool{
		golangciTool: {"golangci-lint-linux", true},
		vetTool:      {"rumblestrip-vet-linux", true},
		guardTool:    {"guard", true},
		reviewTool:   {"review", true},
		psTool:       {"psscriptanalyzer", true},
		archTool:     {"archtest", true},
		sweepTool:    {"sweep", true},
		docsTool:     {"docs", true},
		"mutesting/": {"mutate", true},
		"apidiff/":   {"guard", true},
		testTool:     {"go-test", true},
		specTool:     {"spec", true},
		"race/":      {"go-test", raceRunner},
	}
	for _, tl := range standalone {
		tools[tl.prefix] = caseTool{tl.gate, true}
	}
	return tools
}

// WHY: a case whose tool has no runner would have its findings silently
// unchecked; every tool a want.txt names must have one on this system.
func TestEveryCaseToolHasARunner(t *testing.T) {
	tools := caseTools()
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
	data, err := os.ReadFile(checkWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	jobs := map[string]bool{"review": strings.Contains(string(data), "\n  review:\n")}
	for _, m := range regexp.MustCompile(`(?m)^          - \{ id: ([a-z0-9-]+),`).FindAllStringSubmatch(string(data), -1) {
		jobs[m[1]] = true
	}
	for prefix, tl := range caseTools() {
		if !jobs[tl.gate] {
			t.Errorf("%s: no job of rumblestrip-check.yml runs %s", prefix, tl.gate)
		}
	}
}
