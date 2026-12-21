package proof_test

import (
	"encoding/json"
	"regexp"
	"strconv"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/sweep"
)

const sweepTool = "sweep/"

func sweepFindings(t *testing.T, dir string) []finding {
	t.Helper()
	out := runIn(t, place{dir, []int{1}}, built(t, "rumblestrip"), "sweep", "--json")
	var rows []guardRow
	if err := json.Unmarshal(out, &rows); err != nil {
		t.Fatalf("rumblestrip sweep: %v\n%s", err, out)
	}
	findings := make([]finding, 0, len(rows))
	for _, r := range rows {
		findings = append(findings, finding{tool: sweepTool + r.Rule, file: r.File, line: r.Line, text: r.Message})
	}
	return findings
}

func TestSweepFindsNothingInTheCleanTrial(t *testing.T) {
	check(t, wantsOf(sweepTool), sweepFindings(t, cleanDir))
}

func TestSweepReportsEveryCase(t *testing.T) {
	proveCases(t, sweepTool, sweepFindings)
}

// WHY: a domain rule copied outside the domain is a copy by the measure
// golangci-lint's dupl applies inside a package, so both agree on what a
// copy is.
func TestSweepCallsACopyWhatDuplDoes(t *testing.T) {
	want := regexp.MustCompile(`(?m)^    dupl:\n      threshold: (\d+)$`).FindStringSubmatch(readFile(t, "../internal/lint/golangci.yml"))
	if want == nil {
		t.Fatal("golangci.yml gives dupl no threshold")
	}
	if got := strconv.Itoa(sweep.CopyThreshold); got != want[1] {
		t.Errorf("sweep calls %s syntax units a copy, dupl %s", got, want[1])
	}
}
