package proof_test

import "testing"

const testTool = "test/"

// WHY: the Tests gate runs the app's tests and Rumblestrip's own smoke
// test of the programs it builds; a case breaks the program, and each
// failure is a finding, a test's at the line of the check that failed.
func TestTheTemplatesTestsReportEveryCase(t *testing.T) {
	proveTool(t, testTool)
}
