package proof_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/analyzers/all"
	rscheck "github.com/McReaper/rumblestrip-go/internal/check"
)

const vetTool = "rumblestrip-vet/"

func TestVetFindsNothingInTheCleanTrial(t *testing.T) {
	check(t, wantsOf(vetTool), findingsOf(t, vetTool, changeOf(t)))
}

func TestVetReportsEveryCase(t *testing.T) {
	proveTool(t, vetTool)
}

func TestEveryAnalyzerHasACase(t *testing.T) {
	parallel(t)
	proven := map[string]bool{}
	for _, c := range loadCases(t) {
		for _, w := range c.wants {
			proven[strings.TrimPrefix(w.tool, vetTool)] = true
		}
	}
	for _, a := range all.Analyzers() {
		if !proven[a.Name] {
			t.Errorf("analyzer %s has no case under proof/cases proving it fires on the trial", a.Name)
		}
	}
}

// WHY: each want starts one finding, and every finding has its want: Go
// words the end of its own errors.
func wantFindingsStarting(t *testing.T, findings, wants []string) {
	t.Helper()
	for _, w := range wants {
		if !slices.ContainsFunc(findings, func(f string) bool { return strings.HasPrefix(f, w) }) {
			t.Errorf("no finding starts %q", w)
		}
	}
	if len(findings) != len(wants) {
		t.Errorf("found %d things, want %d:\n%s", len(findings), len(wants), strings.Join(findings, "\n"))
	}
}

// WHY: the analyzers find nothing in a package Go can't load, nor in one
// that imports it. Each fails the gate on its own file, whatever lint's
// typecheck says, and says which package and why. Go's generated test main
// holds none of the module's code, so it has no finding.
func TestTheVetGateFailsOnAPackageThatDoesNotLoad(t *testing.T) {
	t.Setenv("GOPROXY", "off")
	dir := smallApp(t, map[string]string{
		"go.mod":      "module example.com/small\n\ngo 1.26.0\n",
		"a/a.go":      "package a\n\nimport \"example.com/small/b\"\n\nvar A = b.B\n",
		"b/b.go":      "package b\n\nimport \"example.com/small/gone\"\n\nvar B = gone.B\n",
		"b/b_test.go": "package b\n\nimport \"testing\"\n\nfunc TestB(t *testing.T) { t.Log(B) }\n",
	})
	for _, gate := range gatesNamed(t, "rumblestrip-vet") {
		t.Run(gate, func(t *testing.T) {
			wantFindingsStarting(t, gateFindings(t, dir, []string{gate}), []string{
				"a/a.go:1: analysis: example.com/small/a: analysis skipped due to errors in package",
				"b/b.go:1: analysis: example.com/small/b: analysis skipped due to errors in package",
				"b/b.go:3: load: example.com/small/b does not load: could not import example.com/small/gone",
				"b/b.go:3: load: example.com/small/gone does not load: no required module provides package example.com/small/gone; to add it: go get",
			})
		})
	}
}

// WHY: after each edit, the post-edit hook judges the edited directory
// alone, as Linux builds it. Go reports a directory Linux leaves out as a
// package that fails to load: there is nothing to judge in it.
func TestThePostEditVetJudgesADirectoryAsLinuxBuildsIt(t *testing.T) {
	dir := smallApp(t, map[string]string{
		"go.mod":                 "module example.com/small\n\ngo 1.26.0\n",
		"winonly/run_windows.go": "package winonly\n",
		"nested/run_linux.go":    "package nested\n\nfunc Count(xs []int) int {\n\tn := 0\n\tfor _, x := range xs {\n\t\tif x > 0 {\n\t\t\tfor range x {\n\t\t\t\tn++\n\t\t\t}\n\t\t}\n\t}\n\treturn n\n}\n",
		"generate/gen.go":        "//go:build ignore\n\npackage main\n",
	})
	for _, pkg := range []string{"./winonly", "./generate"} {
		if got := vetOf(t, dir, pkg); len(got) > 0 {
			t.Errorf("%s: %q, want nothing", pkg, got)
		}
	}
	if got := vetOf(t, dir, "./nested"); len(got) != 1 || !strings.HasPrefix(got[0], "nested/run_linux.go:7: nesting: ") {
		t.Errorf("./nested: %q, want its nesting", got)
	}
}

// WHY: the post-edit hook calls check.Package: its analyzers' findings,
// the gate having run.
func vetOf(t *testing.T, dir, pkg string) []string {
	t.Helper()
	for _, r := range rscheck.Package(t.Context(), rscheck.Options{Dir: dir}, pkg) {
		if r.ID != "rumblestrip-vet" {
			continue
		}
		if r.Err != nil {
			t.Fatalf("%s on %s: %v", r.Gate, pkg, r.Err)
		}
		return logLines(r.Findings)
	}
	t.Fatalf("check.Package(%s) ran no analyzers", pkg)
	return nil
}
