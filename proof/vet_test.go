package proof_test

import (
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/analyzers/all"
)

const vetTool = "rumblestrip-vet/"

func TestVetFindsNothingInTheCleanTrial(t *testing.T) {
	check(t, wantsOf(vetTool), findingsOf(t, vetTool, changeOf(t)))
}

func TestVetReportsEveryCase(t *testing.T) {
	proveTool(t, vetTool)
}

func TestEveryAnalyzerHasACase(t *testing.T) {
	proven := map[string]bool{}
	for _, c := range loadCases(t) {
		for _, w := range c.wants {
			proven[strings.TrimPrefix(w.tool, vetTool)] = true
		}
	}
	for _, a := range all.Analyzers() {
		if !proven[a.Name] {
			t.Errorf("analyzer %s has no case under proof/cases proving it fires on the trial", a.Name)
		}
	}
}
