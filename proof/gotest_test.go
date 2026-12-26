package proof_test

import "testing"

const testTool = "test/"

// WHY: some rules live in the template's own tests (the smoke test), not
// in a linter; a case breaks the program, and each failing test is a
// finding, at the line of the check that failed.
func TestTheTemplatesTestsReportEveryCase(t *testing.T) {
	proveTool(t, testTool)
}
