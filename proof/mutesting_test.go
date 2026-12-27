package proof_test

import "testing"

// WHY: an app's CI scores mutation in a job of its own, with rumblestrip
// mutate: the proof reads the lived mutants it reports on each change, not
// go-mutesting's own output.
func TestMutationReportsEveryLivedMutant(t *testing.T) {
	parallel(t)
	proveCases(t, "mutesting/", func(t *testing.T, dir string) []finding {
		t.Helper()
		out, _ := runRumblestrip(t, dir, "mutate", "--base", "base")
		return mutateFindings(t, out)
	})
}
