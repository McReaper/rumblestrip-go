package proof_test

import (
	"regexp"
	"strconv"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/sweep"
)

const sweepTool = "sweep/"

func TestSweepFindsNothingInTheCleanTrial(t *testing.T) {
	check(t, wantsOf(sweepTool), findingsOf(t, sweepTool, changeOf(t)))
}

func TestSweepReportsEveryCase(t *testing.T) {
	proveTool(t, sweepTool)
}

// WHY: a domain rule copied outside the domain is a copy by the measure
// golangci-lint's dupl applies inside a package, so both agree on what a
// copy is.
func TestSweepCallsACopyWhatDuplDoes(t *testing.T) {
	parallel(t)
	want := regexp.MustCompile(`(?m)^    dupl:\n      threshold: (\d+)$`).FindStringSubmatch(readFile(t, "../internal/lint/golangci.yml"))
	if want == nil {
		t.Fatal("golangci.yml gives dupl no threshold")
	}
	if got := strconv.Itoa(sweep.CopyThreshold); got != want[1] {
		t.Errorf("sweep calls %s syntax units a copy, dupl %s", got, want[1])
	}
}
