package mutate

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/check"
	"github.com/McReaper/rumblestrip-go/internal/ci"
	"github.com/McReaper/rumblestrip-go/internal/platform/finding"
)

// Result is r as a check's result, for GitHub's annotations and summary,
// when the tests must kill least of the mutants, a share from 0 to 1.
//
// WHY: on GitHub, mutation is one more check: a lived mutant is a finding
// at its line, which the owner reads as the change the tests missed.
func (r Report) Result(least float64) check.Result {
	gate := ci.Mutation()
	res := check.Result{
		ID: gate.ID, Gate: gate.ID, Title: gate.Title,
		Purpose: fmt.Sprintf("The tests catch the changes made to the lines the pull request added: %.0f%% of them at least.", 100*least),
	}
	if r.Score >= least {
		return res
	}
	for _, m := range r.Mutants {
		if m.Killed {
			continue
		}
		change := "removes this code"
		if m.Wrote != "" {
			change = "makes it " + "`" + m.Wrote + "`"
		}
		res.Findings = append(res.Findings, finding.Finding{File: m.File, Line: m.Line, Subject: "the tests still pass when a change " + change + " (" + m.Mutator + ")"})
	}
	return res
}

// Log is r as the log prints it: each mutant that lived, then the score
// of the lines changed since base, against least, the share needed.
func (r Report) Log(base string, least float64) string {
	var b strings.Builder
	killed := 0
	for _, m := range r.Mutants {
		if m.Killed {
			killed++
			continue
		}
		wrote := m.Wrote
		if wrote == "" {
			wrote = "(code removed)"
		}
		fmt.Fprintf(&b, "%s:%d: lived: %s: %s\n", m.File, m.Line, m.Mutator, wrote)
	}
	fmt.Fprintf(&b, "rumblestrip mutate: the tests killed %d of the %d mutants of the lines changed since %s: %.0f%%, %.0f%% needed\n",
		killed, len(r.Mutants), base, 100*r.Score, 100*least)
	if r.ErrorReturns > 0 {
		fmt.Fprintf(&b, "rumblestrip mutate: %d more only drop an error's return, not counted: the compiler and errcheck refuse a dropped error\n", r.ErrorReturns)
	}
	for _, p := range r.Excluded {
		fmt.Fprintf(&b, "rumblestrip mutate: %s not mutated: none of its Go files builds on %s\n", p, runtime.GOOS)
	}
	return b.String()
}
