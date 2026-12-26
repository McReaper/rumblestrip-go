//go:build linux

package proof_test

import "testing"

// WHY: the race detector needs cgo and a C compiler; Rumblestrip's CI runs
// on Linux, where both are present, so this proof is built for Linux only.
func TestRaceDetectorReportsEveryCase(t *testing.T) {
	proveTool(t, "race/")
}
