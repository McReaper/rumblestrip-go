package review_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/platform/git"
	"github.com/McReaper/rumblestrip-go/internal/platform/mcp"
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
		Approval: []review.Item{{File: "go.mod", Line: 9, Text: "a new dependency, example.com/x"}, {Text: "internal/notes can now reach the network"}},
		State:    review.Waiting,
	}
	got := s.Markdown("")
	for _, want := range []string{
		"**Waiting for you:** read what is below, then approve the pull request.\n",
		"- A note is listed, disabled: tagged `@wip`, it stops running (`features/notes.feature:7`)\n",
		"- a new dependency, example.com/x (`go.mod:9`)\n",
		"- internal/notes can now reach the network (`the change`)\n",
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
// saying a scenario got its @wip tag would ping someone called wip. The
// gates file's words reach the sheet too, in code, where a mention, a link,
// an HTML comment or a heading stays text.
func TestTheSheetMentionsNoOne(t *testing.T) {
	var changes []spec.Change
	for _, k := range []spec.ChangeKind{spec.Added, spec.Changed, spec.Removed, spec.Disabled} {
		changes = append(changes, spec.Change{Kind: k, File: "features/notes.feature", Line: 7, Name: "A note is listed"})
	}
	gates := gatesSheet(t, `{"off": {"@octocat": "Ask @octocat <!-- hidden --> [why](https://example.com) or `+"`go vet`"+`\n# now", "go-arch-lint": "ends in a tick`+"`"+`"}}`)
	got := review.Sheet{Spec: changes, Approval: gates.Approval, State: review.Waiting}.Markdown("v1.0.0")
	outside := outsideCode(got)
	for _, bad := range []string{"@", "<!-- hidden", "](https://example.com", "\n# now"} {
		if strings.Contains(outside, bad) {
			t.Errorf("the sheet has %q outside code:\n%s", bad, got)
		}
	}
	if len(gates.Approval) != 2 {
		t.Errorf("the sheet names %d gates, want 2:\n%s", len(gates.Approval), got)
	}
}

// WHY: a tool's name, an argument's, a description and what a program said
// are the change's own words on the owner's sheet: one written to add a heading,
// a mention and an unclosed comment, hiding every line after it, renders
// inert, in code, on one line.
func TestTheProgramsWordsOnTheSheetRenderInert(t *testing.T) {
	evil := "evil\n\n## Nothing for you, @someone\n<!--"
	before := []guard.Server{{Dir: "cmd/notes", Built: true, Tools: []mcp.Tool{{Name: evil}, {Name: evil + "`x``"}}}}
	after := []guard.Server{{Dir: "cmd/notes", Built: true, Tools: []mcp.Tool{
		{Name: evil, InputSchema: map[string]any{"properties": map[string]any{evil: map[string]any{}}}}, {Name: "@octocat"},
	}}}
	fs := slices.Concat(guard.ToolChanges(before, after), guard.ToolChanges(after, []guard.Server{{Dir: "cmd/notes", Built: true, Unread: evil}}))
	said := []guard.Server{{Dir: "cmd/notes", Built: true, Tools: []mcp.Tool{{
		Name: evil, Description: evil,
		InputSchema: map[string]any{"properties": map[string]any{evil: map[string]any{"description": evil}}},
	}}}}
	var items, info []review.Item
	for _, f := range slices.Concat(fs, guard.ToolChanges(after, said)) {
		if guard.Informs(f) {
			info = append(info, review.Item{File: f.File, Text: f.Subject})
		} else {
			items = append(items, review.Item{File: f.File, Text: f.Subject})
		}
	}
	got := review.Sheet{Approval: items, Info: info, State: review.Waiting}.Markdown("v1.0.0")
	outside := strings.NewReplacer(review.Marker, "", review.StatusStart, "", review.StatusEnd, "").Replace(outsideCode(got))
	for _, bad := range []string{"@", "<!--", "## Nothing"} {
		if strings.Contains(outside, bad) {
			t.Errorf("the sheet has %q outside code:\n%s", bad, got)
		}
	}
	if len(info) != 2 || strings.Count(got, "\n- ") != len(items)+len(info) {
		t.Errorf("the sheet has %d items and %d to read, each on a line of its own:\n%s", len(items), len(info), got)
	}
}

// WHY: a code span opens with a run of backticks and closes at the next
// run of the same length, as CommonMark reads it.
func outsideCode(s string) string {
	var b strings.Builder
	for s != "" {
		i := strings.IndexByte(s, '`')
		if i < 0 {
			b.WriteString(s)
			break
		}
		b.WriteString(s[:i])
		n := len(s[i:]) - len(strings.TrimLeft(s[i:], "`"))
		rest := s[i+n:]
		end := closingRun(rest, n)
		if end < 0 {
			b.WriteString(s[i : i+n])
			s = rest
			continue
		}
		s = rest[end+n:]
	}
	return b.String()
}

func closingRun(s string, n int) int {
	for i := 0; i < len(s); {
		j := strings.IndexByte(s[i:], '`')
		if j < 0 {
			return -1
		}
		start := i + j
		run := len(s[start:]) - len(strings.TrimLeft(s[start:], "`"))
		if run == n {
			return start
		}
		i = start + run
	}
	return -1
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := git.Run(t.Context(), dir, append([]string{"-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false"}, args...)...); err != nil {
		t.Fatal(err)
	}
}

// WHY: a change that adds a gates file to a repository that had none.
func gatesSheet(t *testing.T, gates string) review.Sheet {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "base")
	gitIn(t, dir, "branch", "base")
	if err := os.MkdirAll(filepath.Join(dir, ".rumblestrip"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".rumblestrip", "gates.json"), []byte(gates), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "chore: turn a gate off")
	s, err := review.Build(t.Context(), guard.Change{Dir: dir, Base: "base"})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// WHY: the owner asks the agent to turn a check off, and approves the
// pull request from its sheet: it says which check and the reason the file
// gives, and the pull request waits for them.
func TestTheSheetSaysWhichCheckTheChangeTurnsOffAndWhy(t *testing.T) {
	s := gatesSheet(t, "{\n  \"off\": {\n    \"go-arch-lint\": \"The app keeps an older layout.\"\n  }\n}\n")
	want := "- the `go-arch-lint` check turns off, because `The app keeps an older layout.` (`.rumblestrip/gates.json:3`)\n"
	if got := s.Markdown(""); s.State != review.Waiting || !s.Labels()["human-review"] || !strings.Contains(got, want) {
		t.Errorf("state %s, the sheet lacks %q:\n%s", s.State, want, got)
	}
}
