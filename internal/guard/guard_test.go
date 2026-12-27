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

// WHY: git names a file in a hunk's header as it pleases: a tab after a
// name with a space, quotes around one with a control character, a quote
// or a backslash. A hunk's lines are the ones its header counts, so an
// added "++ x" or a removed "-- x" stays a line, and a context line, even
// printed empty, is neither.
func TestParseReadsStatusesRenamesAndEveryLineOfEachHunk(t *testing.T) {
	status := "M\x00a.go\x00R087\x00old/b.go\x00new/b c.go\x00D\x00c_test.go\x00A\x00q\"t\tx\x01.md\x00"
	patch := `diff --git a.go a.go
--- a.go
+++ a.go
@@ -3 +3,3 @@
--- x := 0
++++ y := 1
+x := 1
+y := 2
diff --git old/b.go new/b c.go
--- old/b.go
+++ new/b c.go` + "\t" + `
@@ -10,2 +11,3 @@
 kept

+z
diff --git c_test.go c_test.go
--- c_test.go
+++ /dev/null
@@ -1,2 +0,0 @@
-package c
-
diff --git "q\"t\tx\001.md" "q\"t\tx\001.md"
--- /dev/null
+++ "q\"t\tx\001.md"
@@ -0,0 +1 @@
+note
\ No newline at end of file
`
	d, err := guard.Parse(status, patch)
	if err != nil {
		t.Fatal(err)
	}
	want := guard.Diff{Files: []guard.File{
		{Path: "a.go", Status: 'M', Removed: 1, Gone: []string{"-- x := 0"}, Added: []guard.Line{{N: 3, Text: "+++ y := 1"}, {N: 4, Text: "x := 1"}, {N: 5, Text: "y := 2"}}},
		{Path: "new/b c.go", OldPath: "old/b.go", Status: 'R', Added: []guard.Line{{N: 13, Text: "z"}}},
		{Path: "c_test.go", Status: 'D', Removed: 2, Gone: []string{"package c", ""}},
		{Path: "q\"t\tx\x01.md", Status: 'A', Added: []guard.Line{{N: 1, Text: "note"}}},
	}}
	if diff := cmp.Diff(want, d); diff != "" {
		t.Errorf("Parse (-want +got):\n%s", diff)
	}
}

func TestParseRefusesAStatusWithNoPath(t *testing.T) {
	if _, err := guard.Parse("garbage\n", ""); err == nil {
		t.Fatal("Parse accepted a status with no path")
	}
}

// WHY: a patch the guard can't read whole hides lines from it, so it fails
// rather than judge part of the change: a file the status doesn't list, a
// hunk cut short, a line no hunk holds.
func TestParseRefusesAPatchItCantReadWhole(t *testing.T) {
	for name, patch := range map[string]string{
		"a file the status doesn't list": "--- /dev/null\n+++ b.go\n@@ -0,0 +1 @@\n+x\n",
		"a hunk cut short":               "--- a.go\n+++ a.go\n@@ -1 +1,2 @@\n-x\n+y\n",
		"a line no hunk holds":           "--- a.go\n+++ a.go\n@@ -1 +1 @@\n-x\n?y\n+y\n",
	} {
		if d, err := guard.Parse("M\x00a.go\x00", patch); err == nil {
			t.Errorf("%s: Parse = %+v, want an error", name, d)
		}
	}
}

// WHY: a .gitattributes line makes git print "Binary files differ" for a
// file, git quotes a name with a non-ASCII letter, and an added "++ x"
// reads like a header: the guard reads every line a change adds, whatever
// the repository holds.
func TestReadSeesEveryLineWhateverTheAttributesOrTheNames(t *testing.T) {
	r := newRepo(t)
	r.commit(map[string]string{"kept.go": "package a\n"})
	r.git("branch", "base")
	r.commit(map[string]string{
		".gitattributes": "kept.go -diff\n",
		"kept.go":        "package a\n\nvar kept = 1\n",
		"a b é.go":       "package a\n/*\n++ kept.go\n*/\nvar x = 1\n",
	})
	d, err := guard.Read(t.Context(), r.dir, "base")
	if err != nil {
		t.Fatal(err)
	}
	want := []guard.File{
		{Path: ".gitattributes", Status: 'A', Added: []guard.Line{{N: 1, Text: "kept.go -diff"}}},
		{Path: "a b é.go", Status: 'A', Added: []guard.Line{
			{N: 1, Text: "package a"}, {N: 2, Text: "/*"}, {N: 3, Text: "++ kept.go"}, {N: 4, Text: "*/"}, {N: 5, Text: "var x = 1"},
		}},
		{Path: "kept.go", Status: 'M', Added: []guard.Line{{N: 2, Text: ""}, {N: 3, Text: "var kept = 1"}}},
	}
	if diff := cmp.Diff(want, d.Files); diff != "" {
		t.Errorf("Read (-want +got):\n%s", diff)
	}
}

func rules(fs []guard.Finding) []string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		out = append(out, f.Rule)
	}
	return out
}

// WHY: the owner's approval status holds what is theirs, from a job that
// runs none of the change's code; the guard fails only on a broken rule,
// and on a pull request's rules where its own base is known.
func TestOnlyBrokenRulesBlockAndAPullRequestsOnlyInCI(t *testing.T) {
	d := guard.Diff{Files: []guard.File{
		{Path: "x.go", Status: 'M', Added: []guard.Line{{N: 4, Text: "\tx := 1 //nolint"}}},
		{Path: "AGENTS.md", Status: 'M'},
		{Path: "go.mod", Status: 'M', Added: []guard.Line{{N: 3, Text: "go 1.26.0"}}},
	}}
	all := guard.Check(d)
	if diff := cmp.Diff([]string{"bypass-suppression", "protected-harness", "protected-gomod"}, rules(all)); diff != "" {
		t.Errorf("Check (-want +got):\n%s", diff)
	}
	all = append(all, guard.Finding{Rule: "spec-alone", File: "x.go"})
	for pullRequest, want := range map[bool][]string{
		false: {"bypass-suppression"},
		true:  {"bypass-suppression", "spec-alone"},
	} {
		if diff := cmp.Diff(want, rules(guard.Blocking(all, pullRequest))); diff != "" {
			t.Errorf("pull request %t (-want +got):\n%s", pullRequest, diff)
		}
	}
}

func TestBuildTagsOfRealTargetsPass(t *testing.T) {
	for _, tag := range []string{"//go:build windows", "//go:build !windows && gc", "//go:build go1.25 && linux", "// +build linux", "//go:build !go1.21"} {
		d := guard.Diff{Files: []guard.File{{Path: "a.go", Status: 'A', Added: []guard.Line{{N: 1, Text: tag}}}}}
		if fs := guard.Check(d); len(fs) != 0 {
			t.Errorf("%s: %v", tag, rules(fs))
		}
	}
}

// WHY: the checks build for Linux and Windows, on one architecture, so a
// file its name or a build tag gives another system or an architecture
// escapes them. A file built for neither, the tree shows: see
// TestGuardRefusesAFileNoCheckBuilds.
func TestAFileNamedOrTaggedForAnotherSystemIsABypass(t *testing.T) {
	cases := []struct{ path, line, want string }{
		{"a_darwin.go", "package a", "bypass-system"},
		{"a_linux_arm64_test.go", "package a", "bypass-system"},
		{"a.go", "//go:build unix", "bypass-system"},
		{"a.go", "// +build arm64", "bypass-system"},
		{"a.go", "//go:build kitskip || linux", "bypass-buildtag"},
		{"linux.go", "package a", ""},
		{"a_windows_test.go", "//go:build !linux", ""},
		{"a.go", "//go:build go1.21 && !windows", ""},
	}
	for _, c := range cases {
		d := guard.Diff{Files: []guard.File{{Path: c.path, Status: 'A', Added: []guard.Line{{N: 1, Text: c.line}}}}}
		if got := strings.Join(rules(guard.Check(d)), ","); got != c.want {
			t.Errorf("%s with %q: %q, want %q", c.path, c.line, got, c.want)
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
	if len(got) != 1 || got[0].Rule != "protected-dependency" || got[0].Line != 9 || got[0].Subject != "a new dependency, example.com/new" {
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
		subjects = append(subjects, fmt.Sprintf("%s %d %s", f.Rule, f.Line, f.Subject))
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

// WHY: without its toolchain line, an app builds with whatever Go runs,
// and without its go line, with Go 1.16's language. A line a change
// removes moves the compiler as one it adds does; one it replaces is the
// move the added line already reports.
func TestARemovedGoLineIsTheOwnersAsAnAddedOneIs(t *testing.T) {
	d := guard.Diff{Files: []guard.File{
		{Path: "go.mod", Status: 'M', Gone: []string{"toolchain go1.26.12", "\texample.com/old v1.0.0"}},
		{Path: "sub/go.mod", Status: 'M', Gone: []string{"go 1.26.0 // needed", "toolchain go1.26.12"}, Added: []guard.Line{{N: 3, Text: "go 1.27.0"}}},
		{Path: "other/go.mod", Status: 'M', Gone: []string{"\tgo 1.26.0 // needed"}},
	}}
	var subjects []string
	for _, f := range guard.Check(d) {
		subjects = append(subjects, fmt.Sprintf("%s %s:%d %s", f.Rule, f.File, f.Line, f.Subject))
	}
	want := []string{
		"protected-gomod go.mod:0 the toolchain line, go1.26.12, is removed",
		"protected-gomod sub/go.mod:3 the go line moves to 1.27.0",
		"protected-gomod sub/go.mod:0 the toolchain line, go1.26.12, is removed",
		"protected-gomod other/go.mod:0 the go line, 1.26.0, is removed",
	}
	if diff := cmp.Diff(want, subjects); diff != "" {
		t.Errorf("Check (-want +got):\n%s", diff)
	}
}

// WHY: when only the dependencies moved, a power came through a library the
// app already called. One that stays inside the program merges on the
// checks; one that reaches outside waits, naming the library (ADR 10). A
// change to the code leaves the owner every new power. The owner reads the
// module's root package by that name.
func TestADependencyMoveLeavesTheOwnerOnlyThePowersThatReachOutside(t *testing.T) {
	before := []capslock.Capability{{Dir: "internal/analyzers/x", Name: "FILES"}}
	after := []capslock.Capability{
		{Dir: "internal/analyzers/x", Name: "FILES"},
		{Dir: "internal/analyzers/x", Name: "UNSAFE_POINTER", File: "internal/analyzers/x/x.go", Line: 4, Via: "golang.org/x/tools/go/ast/inspector"},
		{Dir: "internal/notes/internal/infra", Name: "NETWORK", File: "internal/notes/internal/infra/sso.go", Line: 9, Via: "example.com/sso"},
		{Dir: ".", Name: "REFLECT", File: "main.go", Line: 7, Via: "encoding/json"},
	}
	var subjects []string
	for _, f := range guard.Gained(before, after, true) {
		subjects = append(subjects, fmt.Sprintf("%s:%d %s", f.File, f.Line, f.Subject))
	}
	want := []string{"internal/notes/internal/infra/sso.go:9 internal/notes/internal/infra can now reach the network, through example.com/sso, which it already called"}
	if !slices.Equal(subjects, want) {
		t.Errorf("the dependencies moved: %q, want %q", subjects, want)
	}
	subjects = nil
	for _, f := range guard.Gained(before, after, false) {
		subjects = append(subjects, f.Subject)
	}
	want = []string{"internal/analyzers/x can now bypass Go's type safety", "internal/notes/internal/infra can now reach the network", "the module's root package can now call code chosen as it runs"}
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
		subjects = append(subjects, f.Rule+" "+f.Subject)
	}
	for _, f := range guard.Check(guard.Diff{Files: []guard.File{more}}) {
		subjects = append(subjects, f.Rule+" "+f.Subject)
	}
	want := []string{"protected-harness Rumblestrip moves to v0.10.0", "protected-harness the CI or the code owners changed"}
	if !slices.Equal(subjects, want) {
		t.Errorf("subjects %q, want %q", subjects, want)
	}
}
