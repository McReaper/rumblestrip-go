package review_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/git"
	"github.com/McReaper/rumblestrip-go/internal/review"
	"github.com/McReaper/rumblestrip-go/internal/spec"
)

func TestASheetWithNothingForTheOwnerSaysTheChangeMergesByItself(t *testing.T) {
	s := review.Sheet{State: review.NothingToApprove}
	want := review.Marker + "\n" + review.StatusStart + "\n⏳ The checks are running. Nothing for you: Rumblestrip merges it once they pass.\n" + review.StatusEnd + "\n" +
		"\n<sub>[Rumblestrip](https://github.com/McReaper/rumblestrip-go) v1.2.3</sub>\n"
	if got := s.Markdown("v1.2.3"); got != want {
		t.Errorf("Markdown() = %q, want %q", got, want)
	}
	if s.Labels()["human-review"] {
		t.Error("an empty sheet earns human-review")
	}
}

func TestASheetListsTheSpecFirstThenWhatElseNeedsApproval(t *testing.T) {
	s := review.Sheet{
		Spec:     []spec.Change{{Kind: spec.Disabled, File: "features/notes.feature", Line: 7, Name: "A note is listed"}},
		Approval: []review.Item{{File: "go.mod", Line: 9, Text: "a new dependency, example.com/x"}, {Text: "this change touches 401 production lines, the limit is 400"}},
		State:    review.Waiting,
	}
	got := s.Markdown("")
	for _, want := range []string{
		"**Waiting for you:** read what is below, then approve the pull request.\n",
		"- A note is listed, disabled: tagged `@wip`, it stops running (`features/notes.feature:7`)\n",
		"- a new dependency, example.com/x (`go.mod:9`)\n",
		"- this change touches 401 production lines, the limit is 400 (`the change`)\n",
		"<sub>[Rumblestrip](https://github.com/McReaper/rumblestrip-go)</sub>\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the sheet lacks %q:\n%s", want, got)
		}
	}
	if strings.Index(got, "The spec") > strings.Index(got, "Also yours") {
		t.Errorf("the spec comes after the rest:\n%s", got)
	}
	if !s.Labels()["human-review"] {
		t.Error("a sheet waiting for the owner lacks human-review")
	}
}

func TestTheSheetSaysAKindOfChangeOnceWithEachOfItsFiles(t *testing.T) {
	s := review.Sheet{
		Approval: []review.Item{
			{File: ".github/workflows/rumblestrip.yml", Text: "the CI or the code owners changed"},
			{File: "go.mod", Line: 9, Text: "a new dependency, example.com/x"},
			{File: ".github/workflows/rumblestrip-approval.yml", Text: "the CI or the code owners changed"},
		},
		State: review.Waiting,
	}
	got := s.Markdown("")
	want := "- the CI or the code owners changed (`.github/workflows/rumblestrip.yml`, `.github/workflows/rumblestrip-approval.yml`)\n- a new dependency, example.com/x (`go.mod:9`)\n"
	if !strings.Contains(got, want) {
		t.Errorf("the sheet lacks %q:\n%s", want, got)
	}
}

// WHY: the label tells the owner which pull requests wait for them; once
// they approved, it goes.
func TestTheStatusAndTheLabelFollowTheOwnersApproval(t *testing.T) {
	for _, c := range []struct {
		state       review.State
		says        string
		humanReview bool
	}{
		{review.NothingToApprove, "Nothing for you: Rumblestrip merges it once they pass.", false},
		{review.Waiting, "**Waiting for you:**", true},
		{review.Approved, "You approved what is yours: Rumblestrip merges it once they pass.", false},
	} {
		s := review.Sheet{State: c.state}
		if !strings.Contains(s.Status(), c.says) || s.Labels()["human-review"] != c.humanReview {
			t.Errorf("%s: status %q, human-review %v", c.state, s.Status(), s.Labels()["human-review"])
		}
	}
}

// WHY: GitHub notifies the account an @name outside code names: a sheet
// saying a scenario got its @wip tag would ping someone called wip.
func TestTheSheetMentionsNoOne(t *testing.T) {
	var changes []spec.Change
	for _, k := range []spec.ChangeKind{spec.Added, spec.Changed, spec.Removed, spec.Disabled} {
		changes = append(changes, spec.Change{Kind: k, File: "features/notes.feature", Line: 7, Name: "A note is listed"})
	}
	got := review.Sheet{Spec: changes, State: review.Waiting}.Markdown("v1.0.0")
	outside := regexp.MustCompile("`[^`]*`").ReplaceAllString(got, "")
	if strings.Contains(outside, "@") {
		t.Errorf("the sheet has an @ outside code:\n%s", got)
	}
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := git.Run(t.Context(), dir, append([]string{"-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false"}, args...)...); err != nil {
		t.Fatal(err)
	}
}

// WHY: the owner asks the agent to turn a check off, and approves the
// pull request from its sheet: it says which check and the reason the file
// gives, and the pull request waits for them.
func TestTheSheetSaysWhichCheckTheChangeTurnsOffAndWhy(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "base")
	gitIn(t, dir, "branch", "base")
	if err := os.MkdirAll(filepath.Join(dir, ".rumblestrip"), 0o750); err != nil {
		t.Fatal(err)
	}
	gates := "{\n  \"off\": {\n    \"go-arch-lint\": \"The app keeps an older layout.\"\n  }\n}\n"
	if err := os.WriteFile(filepath.Join(dir, ".rumblestrip", "gates.json"), []byte(gates), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "chore: turn go-arch-lint off")
	s, err := review.Build(t.Context(), dir, "base")
	if err != nil {
		t.Fatal(err)
	}
	want := "- the go-arch-lint check turns off, because \"The app keeps an older layout.\" (`.rumblestrip/gates.json:3`)\n"
	if got := s.Markdown(""); s.State != review.Waiting || !s.Labels()["human-review"] || !strings.Contains(got, want) {
		t.Errorf("state %s, the sheet lacks %q:\n%s", s.State, want, got)
	}
}
