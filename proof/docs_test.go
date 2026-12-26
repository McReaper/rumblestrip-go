package proof_test

import "testing"

const docsTool = "docs/"

func TestDocsOweNothingInTheCleanTrial(t *testing.T) {
	check(t, wantsOf(docsTool), findingsOf(t, docsTool, changeOf(t)))
}

func TestDocsReportEveryCase(t *testing.T) {
	for _, c := range loadCases(t) {
		if !c.uses(docsTool) {
			continue
		}
		if !c.isolated {
			t.Errorf("case %s: a docs case is one change: mark it !isolated", c.name)
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			check(t, wantsOf(docsTool, c), findingsOf(t, docsTool, changeOf(t, c)))
		})
	}
}
