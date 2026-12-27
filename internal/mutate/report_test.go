package mutate_test

import (
	"runtime"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/mutate"
	"github.com/google/go-cmp/cmp"
)

func report() mutate.Report {
	return mutate.Report{
		Mutants: []mutate.Mutant{
			{File: "a.go", Line: 3, Mutator: "branch/if", Killed: true},
			{File: "a.go", Line: 5, Mutator: "expression/comparison", Wrote: "x >= 1"},
			{File: "b.go", Line: 9, Mutator: "statement/remove"},
		},
		Score: 1.0 / 3, ErrorReturns: 2, Excluded: []string{"./win"},
	}
}

// WHY: on GitHub, each mutant that lived is a finding at its line, the
// change the tests missed, once fewer than the share needed were killed.
func TestResultFindsEachLivedMutantBelowTheShare(t *testing.T) {
	r := report().Result(0.8)
	var got []string
	for _, f := range r.Findings {
		got = append(got, f.String())
	}
	want := []string{
		"a.go:5: the tests still pass when a change makes it `x >= 1` (expression/comparison)",
		"b.go:9: the tests still pass when a change removes this code (statement/remove)",
	}
	if diff := cmp.Diff(want, got); diff != "" || r.ID != "mutate" || r.Purpose != "The tests catch the changes made to the lines the pull request added: 80% of them at least." {
		t.Errorf("Result %q, %q (-want +got):\n%s", r.ID, r.Purpose, diff)
	}
	if r := report().Result(0.3); len(r.Findings) > 0 {
		t.Errorf("a score above the share: findings %v", r.Findings)
	}
}

// WHY: the log lists each mutant that lived, then the score against the
// share needed, and what wasn't counted or mutated.
func TestLogSaysWhatLivedAndTheScore(t *testing.T) {
	want := "a.go:5: lived: expression/comparison: x >= 1\n" +
		"b.go:9: lived: statement/remove: (code removed)\n" +
		"rumblestrip mutate: the tests killed 1 of the 3 mutants of the lines changed since origin/main: 33%, 80% needed\n" +
		"rumblestrip mutate: 2 more only drop an error's return, not counted: the compiler and errcheck refuse a dropped error\n" +
		"rumblestrip mutate: ./win not mutated: none of its Go files builds on " + runtime.GOOS + "\n"
	if diff := cmp.Diff(want, report().Log("origin/main", 0.8)); diff != "" {
		t.Errorf("Log (-want +got):\n%s", diff)
	}
}
