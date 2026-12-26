package guard_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/capslock"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/google/go-cmp/cmp"
)

func TestParseReadsStatusesRenamesAndAddedLines(t *testing.T) {
	status := "M\ta.go\nR087\told/b.go\tnew/b.go\nD\tc_test.go\n"
	numstat := "2\t1\ta.go\n1\t3\t{old => new}/b.go\n0\t9\tc_test.go\n"
	patch := "--- a.go\n+++ a.go\n@@ -3,1 +3,2 @@\n-x := 0\n+x := 1\n+y := 2\n+++ new/b.go\n@@ -10,0 +11 @@\n+z\n+++ /dev/null\n"
	d, err := guard.Parse(status, numstat, patch)
	if err != nil {
		t.Fatal(err)
	}
	want := guard.Diff{Files: []guard.File{
		{Path: "a.go", Status: 'M', Removed: 1, Gone: []string{"x := 0"}, Added: []guard.Line{{N: 3, Text: "x := 1"}, {N: 4, Text: "y := 2"}}},
		{Path: "new/b.go", OldPath: "old/b.go", Status: 'R', Removed: 3, Added: []guard.Line{{N: 11, Text: "z"}}},
		{Path: "c_test.go", Status: 'D', Removed: 9},
	}}
	if diff := cmp.Diff(want, d); diff != "" {
		t.Errorf("Parse (-want +got):\n%s", diff)
	}
}

func TestParseRefusesAnUnknownStatusLine(t *testing.T) {
	if _, err := guard.Parse("garbage\n", "", ""); err == nil {
		t.Fatal("Parse accepted a status line with no path")
	}
}

func rules(fs []guard.Finding) []string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		out = append(out, f.Rule)
	}
	return out
}

func TestProtectedChangesBlockOnlyAtMergeUntilApprovedAndBypassesAlways(t *testing.T) {
	d := guard.Diff{Files: []guard.File{
		{Path: "x.go", Status: 'M', Added: []guard.Line{{N: 4, Text: "\tx := 1 //nolint"}}},
		{Path: "AGENTS.md", Status: 'M'},
		{Path: "go.mod", Status: 'M', Added: []guard.Line{{N: 3, Text: "go 1.26.0"}}},
	}}
	all := guard.Check(d)
	if diff := cmp.Diff([]string{"bypass-suppression", "protected-harness", "protected-gomod"}, rules(all)); diff != "" {
		t.Errorf("Check (-want +got):\n%s", diff)
	}
	cases := []struct {
		name         string
		ci, approved bool
		want         []string
	}{
		{"locally, only the bypass", false, false, []string{"bypass-suppression"}},
		{"in CI, unapproved, all of them", true, false, []string{"bypass-suppression", "protected-harness", "protected-gomod"}},
		{"in CI, approved, still the bypass", true, true, []string{"bypass-suppression"}},
	}
	for _, c := range cases {
		covered, err := guard.Covered(t.Context(), all, guard.Approval{Dir: ".", Head: c.approved})
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(c.want, rules(guard.Blocking(all, c.ci, covered))); diff != "" {
			t.Errorf("%s (-want +got):\n%s", c.name, diff)
		}
	}
}

func TestBuildTagsOfRealTargetsPass(t *testing.T) {
	for _, tag := range []string{"//go:build windows", "//go:build !windows && (amd64 || arm64)", "//go:build go1.25 && unix", "// +build linux"} {
		d := guard.Diff{Files: []guard.File{{Path: "a.go", Status: 'A', Added: []guard.Line{{N: 1, Text: tag}}}}}
		if fs := guard.Check(d); len(fs) != 0 {
			t.Errorf("%s: %v", tag, rules(fs))
		}
	}
}

func TestADeletedFileIsNeverABypass(t *testing.T) {
	d := guard.Diff{Files: []guard.File{{Path: "_old/a.go", Status: 'D', Removed: 3}}}
	if fs := guard.Check(d); len(fs) != 0 {
		t.Errorf("Check = %v", rules(fs))
	}
}

func TestTheModuleIsTheFirstInternalSegment(t *testing.T) {
	added := []guard.Line{{N: 1, Text: "package x"}}
	d := guard.Diff{Files: []guard.File{
		{Path: "internal/notes/internal/big/a.go", Status: 'A', Added: added},
		{Path: "internal/notes/b.go", Status: 'A', Added: added},
	}}
	if fs := guard.Check(d); len(fs) != 0 {
		t.Errorf("one module counted as several: %v", fs)
	}
}

// WHY: a major past v1 changes the module's path, /v43 or .v3 on gopkg.in:
// the module the app had, at its next major, is a bump, not a new one.
func TestANewDependencyIsTheOwnersCallButABumpOrAnIndirectOneIsNot(t *testing.T) {
	d := guard.Diff{Files: []guard.File{{
		Path: "go.mod", Status: 'M',
		Gone: []string{
			"\texample.com/old v1.0.0", "\texample.com/was v1.0.0 // indirect",
			"\texample.com/maj/v42 v42.0.0", "\texample.com/one v1.9.0", "\tgopkg.in/yaml.v2 v2.4.0",
		},
		Added: []guard.Line{
			{N: 7, Text: "\texample.com/old v1.1.0"},
			{N: 8, Text: "\texample.com/was v1.0.0"},
			{N: 9, Text: "\texample.com/new v0.1.0"},
			{N: 10, Text: "\texample.com/dep v0.1.0 // indirect"},
			{N: 11, Text: "\texample.com/maj/v43 v43.1.1"},
			{N: 12, Text: "\texample.com/one/v2 v2.0.0"},
			{N: 13, Text: "\tgopkg.in/yaml.v3 v3.0.1"},
		},
	}}}
	got := guard.Check(d)
	if len(got) != 1 || got[0].Rule != "protected-dependency" || got[0].Line != 9 || got[0].Subject() != "a new dependency, example.com/new" {
		t.Errorf("Check = %+v", got)
	}
}

// WHY: go.mod takes a tab between a line's name and its version, and a
// comment after it. Neither hides a move of the compiler.
func TestTheGoLineMovesUnderATabOrAComment(t *testing.T) {
	d := guard.Diff{Files: []guard.File{{
		Path: "go.mod", Status: 'M',
		Added: []guard.Line{
			{N: 3, Text: "go\t1.27.0"},
			{N: 5, Text: "toolchain go1.27.1 // needed by a dependency"},
			{N: 6, Text: "go 1.27.2//no space"},
		},
	}}}
	var subjects []string
	for _, f := range guard.Check(d) {
		subjects = append(subjects, fmt.Sprintf("%s %d %s", f.Rule, f.Line, f.Subject()))
	}
	want := []string{
		"protected-gomod 3 the go line moves to 1.27.0",
		"protected-gomod 5 the toolchain line moves to go1.27.1",
		"protected-gomod 6 the go line moves to 1.27.2",
	}
	if diff := cmp.Diff(want, subjects); diff != "" {
		t.Errorf("Check (-want +got):\n%s", diff)
	}
}

// WHY: when only the dependencies moved, a power came through a library the
// app already called. One that stays inside the program merges on the
// checks; one that reaches outside waits, naming the library (ADR 10). A
// change to the code leaves the owner every new power.
func TestADependencyMoveLeavesTheOwnerOnlyThePowersThatReachOutside(t *testing.T) {
	before := []capslock.Capability{{Dir: "internal/analyzers/x", Name: "FILES"}}
	after := []capslock.Capability{
		{Dir: "internal/analyzers/x", Name: "FILES"},
		{Dir: "internal/analyzers/x", Name: "UNSAFE_POINTER", File: "internal/analyzers/x/x.go", Line: 4, Via: "golang.org/x/tools/go/ast/inspector"},
		{Dir: "internal/notes/internal/infra", Name: "NETWORK", File: "internal/notes/internal/infra/sso.go", Line: 9, Via: "example.com/sso"},
	}
	var subjects []string
	for _, f := range guard.Gained(before, after, true) {
		subjects = append(subjects, fmt.Sprintf("%s:%d %s", f.File, f.Line, f.Subject()))
	}
	want := []string{"internal/notes/internal/infra/sso.go:9 internal/notes/internal/infra can now reach the network, through example.com/sso, which it already called"}
	if !slices.Equal(subjects, want) {
		t.Errorf("the dependencies moved: %q, want %q", subjects, want)
	}
	subjects = nil
	for _, f := range guard.Gained(before, after, false) {
		subjects = append(subjects, f.Subject())
	}
	want = []string{"internal/analyzers/x can now bypass Go's type safety", "internal/notes/internal/infra can now reach the network"}
	if !slices.Equal(subjects, want) {
		t.Errorf("the code changed: %q, want %q", subjects, want)
	}
}

// WHY: a change that only moves Rumblestrip's pin tells the owner which
// version they approve and merge; one that also changes anything else in
// the caller reads as any change to the CI.
func TestAPinMoveSaysWhichRumblestripTheOwnerApproves(t *testing.T) {
	pin := "      uses: McReaper/rumblestrip-go/.github/workflows/rumblestrip-check.yml@"
	moved := guard.File{
		Path: ".github/workflows/rumblestrip.yml", Status: 'M',
		Gone:  []string{pin + strings.Repeat("a", 40) + " # v0.9.0"},
		Added: []guard.Line{{N: 20, Text: pin + strings.Repeat("b", 40) + " # v0.10.0"}},
	}
	more := moved
	more.Added = append(slices.Clone(moved.Added), guard.Line{N: 21, Text: "      contents: write"})
	var subjects []string
	for _, f := range guard.Check(guard.Diff{Files: []guard.File{moved}}) {
		subjects = append(subjects, f.Rule+" "+f.Subject())
	}
	for _, f := range guard.Check(guard.Diff{Files: []guard.File{more}}) {
		subjects = append(subjects, f.Rule+" "+f.Subject())
	}
	want := []string{"protected-harness Rumblestrip moves to v0.10.0", "protected-harness the CI or the code owners changed"}
	if !slices.Equal(subjects, want) {
		t.Errorf("subjects %q, want %q", subjects, want)
	}
}
