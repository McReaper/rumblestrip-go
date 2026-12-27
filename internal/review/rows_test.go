package review_test

import (
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/review"
	"github.com/McReaper/rumblestrip-go/internal/spec"
	"github.com/google/go-cmp/cmp"
)

// WHY: review --json lists the sheet's items as rows, the spec's first by
// kind of change, then what the owner approves, then what they may read;
// a sheet with none is an empty list, never null.
func TestRowsListTheSpecThenTheApprovalThenTheInformation(t *testing.T) {
	s := review.Sheet{
		Spec:     []spec.Change{{Kind: spec.Added, Name: "Add a note", File: "features/notes.feature", Line: 3}},
		Approval: []review.Item{{File: "go.mod", Line: 5, Text: "a new dependency"}},
		Info:     []review.Item{{File: "cmd/notes", Text: "a tool's new words"}},
	}
	want := []review.Row{
		{Section: "spec-added", File: "features/notes.feature", Line: 3, Text: "Add a note"},
		{Section: "approval", File: "go.mod", Line: 5, Text: "a new dependency"},
		{Section: "information", File: "cmd/notes", Text: "a tool's new words"},
	}
	if diff := cmp.Diff(want, s.Rows()); diff != "" {
		t.Errorf("Rows (-want +got):\n%s", diff)
	}
	if rows := (review.Sheet{}).Rows(); rows == nil || len(rows) != 0 {
		t.Errorf("an empty sheet's rows = %#v, want an empty list", rows)
	}
}

// WHY: the label step adds a label the sheet earns and removes the others,
// in the order of their names.
func TestLabelLinesAddTheLabelsTheSheetEarns(t *testing.T) {
	for state, want := range map[review.State]string{review.Waiting: "+human-review\n", review.Approved: "-human-review\n", review.NothingToApprove: "-human-review\n"} {
		if got := review.LabelLines(review.Sheet{State: state}.Labels()); got != want {
			t.Errorf("a sheet %s: LabelLines = %q, want %q", state, got, want)
		}
	}
	if got, want := review.LabelLines(map[string]bool{"spec": true, "human-review": false, "api": true}), "+api\n-human-review\n+spec\n"; got != want {
		t.Errorf("three labels: LabelLines = %q, want %q", got, want)
	}
}
