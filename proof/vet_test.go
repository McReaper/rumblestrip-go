package proof_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/analyzers/all"
)

const vetTool = "rumblestrip-vet/"

func TestVetFindsNothingInTheCleanTrial(t *testing.T) {
	check(t, wantsOf(vetTool), findingsOf(t, vetTool, changeOf(t)))
}

func TestVetReportsEveryCase(t *testing.T) {
	proveTool(t, vetTool)
}

func TestEveryAnalyzerHasACase(t *testing.T) {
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
// typecheck says, and says which package and why.
func TestTheVetGateFailsOnAPackageThatDoesNotLoad(t *testing.T) {
	t.Setenv("GOPROXY", "off")
	dir := smallApp(t, map[string]string{
		"go.mod": "module example.com/small\n\ngo 1.26.0\n",
		"a/a.go": "package a\n\nimport \"example.com/small/b\"\n\nvar A = b.B\n",
		"b/b.go": "package b\n\nimport \"example.com/small/gone\"\n\nvar B = gone.B\n",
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

// WHY: a load that finds no package leaves the analyzers nothing to read.
// Where the module holds Go that Go builds for no target, the gate fails;
// files Go never builds don't count.
func TestTheVetGateFailsWhenItLoadsNoPackage(t *testing.T) {
	linuxOnly := smallApp(t, map[string]string{
		"go.mod":          "module example.com/small\n\ngo 1.26.0\n",
		"_old.go":         "package small\n",
		"a/testdata/x.go": "package x\n",
		"notes_linux.go":  "package small\n",
	})
	none := smallApp(t, map[string]string{
		"go.mod":        "module example.com/small\n\ngo 1.26.0\n",
		"_old.go":       "package small\n",
		"testdata/x.go": "package x\n",
	})
	for _, gate := range gatesNamed(t, "rumblestrip-vet") {
		var want []string
		if gate == "rumblestrip-vet-windows" {
			want = []string{"notes_linux.go:1: load: ./... loaded no package for windows, though the module holds Go files"}
		}
		if got := gateFindings(t, linuxOnly, []string{gate}); !slices.Equal(got, want) {
			t.Errorf("a module that builds for Linux only: %s found %q, want %q", gate, got, want)
		}
		if got := gateFindings(t, none, []string{gate}); len(got) > 0 {
			t.Errorf("a module with no Go to build: %s found %q", gate, got)
		}
	}
}
