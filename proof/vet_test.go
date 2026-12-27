package proof_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/analyzers/all"
	rscheck "github.com/McReaper/rumblestrip-go/internal/check"
	"github.com/McReaper/rumblestrip-go/internal/guard"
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

// WHY: a load that finds no package leaves the analyzers nothing to read.
// Where the module holds Go that Go builds for one target only, the gate
// fails for the other.
func TestTheVetGateFailsWhenItLoadsNoPackage(t *testing.T) {
	linuxOnly := smallApp(t, map[string]string{
		"go.mod":          "module example.com/small\n\ngo 1.26.0\n",
		"_old.go":         "package small\n",
		"a/testdata/x.go": "package x\n",
		"notes_linux.go":  "package small\n",
	})
	for _, gate := range gatesNamed(t, "rumblestrip-vet") {
		var want []string
		if gate == "rumblestrip-vet-windows" {
			want = []string{"notes_linux.go:1: load: ./... loaded no package for windows, though the module holds Go files"}
		}
		if got := gateFindings(t, linuxOnly, []string{gate}); !slices.Equal(got, want) {
			t.Errorf("a module that builds for Linux only: %s found %q, want %q", gate, got, want)
		}
	}
}

// WHY: ./... finds no package in a module whose only Go is what Go never
// builds here: behind _, . or testdata, in vendor/ or another module, or
// behind a tag no target sets. That is no code left unread.
func TestTheVetGateCountsOnlyTheGoATargetBuilds(t *testing.T) {
	for name, unbuilt := range map[string]map[string]string{
		"ignored names":  {"_old.go": "package small\n", ".hidden/x.go": "package x\n", "testdata/x.go": "package x\n"},
		"vendor":         {"vendor/v/v.go": "package v\n"},
		"another module": {"tools/go.mod": "module example.com/small/tools\n\ngo 1.26.0\n", "tools/tools.go": "package tools\n"},
		"ignore tag":     {"gen.go": "//go:build ignore\n\npackage main\n"},
		"tools tag":      {"register.go": "//go:build tools\n\npackage small\n"},
	} {
		unbuilt["go.mod"] = "module example.com/small\n\ngo 1.26.0\n"
		if got := gateFindings(t, smallApp(t, unbuilt), gatesNamed(t, "rumblestrip-vet")); len(got) > 0 {
			t.Errorf("a module with only %s: %q, want nothing", name, got)
		}
	}
}

// WHY: after each edit, the post-edit hook judges the edited directory
// alone, for each system. Go reports a directory a system leaves out as a
// package that fails to load: it is that system's to skip, and the other's
// to judge.
func TestThePostEditVetLeavesADirectoryToTheSystemsThatBuildIt(t *testing.T) {
	dir := smallApp(t, map[string]string{
		"go.mod":                 "module example.com/small\n\ngo 1.26.0\n",
		"winonly/run_windows.go": "package winonly\n\nfunc Count(xs []int) int {\n\tn := 0\n\tfor _, x := range xs {\n\t\tif x > 0 {\n\t\t\tfor range x {\n\t\t\t\tn++\n\t\t\t}\n\t\t}\n\t}\n\treturn n\n}\n",
		"linuxonly/run_linux.go": "package linuxonly\n",
		"generate/gen.go":        "//go:build ignore\n\npackage main\n",
	})
	for _, pkg := range []string{"./linuxonly", "./generate"} {
		if got := vetOf(t, dir, pkg); len(got["linux"])+len(got["windows"]) > 0 {
			t.Errorf("%s: %q, want nothing", pkg, got)
		}
	}
	got := vetOf(t, dir, "./winonly")
	if len(got["linux"]) > 0 || len(got["windows"]) != 1 || !strings.HasPrefix(got["windows"][0], "winonly/run_windows.go:7: nesting: ") {
		t.Errorf("./winonly: %q, want its nesting on Windows alone", got)
	}
}

// WHY: the post-edit hook calls check.Package: its analyzers' findings,
// per system, each gate having run.
func vetOf(t *testing.T, dir, pkg string) map[string][]string {
	t.Helper()
	got := map[string][]string{}
	for _, r := range rscheck.Package(t.Context(), rscheck.Options{Dir: dir}, pkg) {
		if goos, vet := strings.CutPrefix(r.ID, "rumblestrip-vet-"); vet {
			got[goos] = logLines(r.Findings)
		}
		if strings.HasPrefix(r.ID, "rumblestrip-vet-") && r.Err != nil {
			t.Fatalf("%s on %s: %v", r.Gate, pkg, r.Err)
		}
	}
	if len(got) != len(guard.Systems()) {
		t.Fatalf("check.Package(%s) ran the analyzers for %d systems: %q", pkg, len(got), got)
	}
	return got
}
