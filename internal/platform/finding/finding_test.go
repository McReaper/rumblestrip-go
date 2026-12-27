package finding_test

import (
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/finding"
)

// WHY: the agent, the proofs and every --json read a finding's line and
// message as the gates always wrote them: each place a finding can have,
// and each part of its sentence it may lack.
func TestAFindingReadsAsTheLogHasAlwaysWrittenIt(t *testing.T) {
	for _, c := range []struct {
		f             finding.Finding
		line, message string
	}{
		{
			finding.Finding{Rule: "bypass-suppression", Criterion: "T2", File: "a.go", Line: 3, Subject: "a finding is fixed, not silenced", Fix: "remove the suppression"},
			"a.go:3: bypass-suppression: T2: a finding is fixed, not silenced: remove the suppression", "T2: a finding is fixed, not silenced: remove the suppression",
		},
		{
			finding.Finding{Rule: "size-lines", Criterion: "T3", Subject: "this change touches 408 lines", Fix: "split it"},
			":0: size-lines: T3: this change touches 408 lines: split it", "T3: this change touches 408 lines: split it",
		},
		{
			finding.Finding{File: "a.go", Line: 12, Column: 5, Subject: "Error return value is not checked (errcheck)"},
			"a.go:12:5: Error return value is not checked (errcheck)", "Error return value is not checked (errcheck)",
		},
		{
			finding.Finding{Rule: "TestX", File: "internal/x", Line: finding.NoLine, Subject: "race detected"},
			"internal/x: TestX: race detected", "race detected",
		},
		{
			finding.Finding{Rule: "title", Line: finding.NoLine, Subject: "the title is no conventional commit"},
			"title: the title is no conventional commit", "the title is no conventional commit",
		},
		{
			finding.Finding{File: "go.mod", Line: 4, Subject: "the tests still pass"},
			"go.mod:4: the tests still pass", "the tests still pass",
		},
	} {
		if got := c.f.String(); got != c.line {
			t.Errorf("%+v: String() = %q, want %q", c.f, got, c.line)
		}
		if got := c.f.Message(); got != c.message {
			t.Errorf("%+v: Message() = %q, want %q", c.f, got, c.message)
		}
	}
}
