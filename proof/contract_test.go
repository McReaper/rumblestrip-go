package proof_test

import "testing"

// WHY: a library's exported API is a contract (E5): the guard runs apidiff
// on the change's base and head, and reports what breaks callers.
func TestApidiffFindsNothingInTheCleanTrial(t *testing.T) {
	check(t, wantsOf("apidiff/"), findingsOf(t, "apidiff/", changeOf(t)))
}

func TestApidiffReportsEveryCase(t *testing.T) {
	proveTool(t, "apidiff/")
}
