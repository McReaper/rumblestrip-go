package layout_test

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/analyzers/layout"
	"golang.org/x/tools/go/analysis"
)

// WHY: every analyzer that keys on the layout asks these questions of a
// package's path; a part told wrong lets a rule miss the code it holds, or
// judge code it doesn't, so each part's path is told from its neighbours'.
func TestEachPartOfTheLayoutIsToldByItsPath(t *testing.T) {
	type parts struct{ main, contract, domain, slice, platform bool }
	for _, c := range []struct {
		path, name string
		want       parts
	}{
		{"example.com/app/cmd/notes", "main", parts{main: true}},
		{"example.com/app/internal/notes", "notes", parts{contract: true}},
		{"example.com/app/internal/notes/internal/domain", "domain", parts{domain: true}},
		{"example.com/app/internal/notes/internal/domain/title", "title", parts{domain: true}},
		{"example.com/app/internal/notes/internal/domainrules", "domainrules", parts{slice: true}},
		{"example.com/app/internal/notes/internal/add", "add", parts{slice: true}},
		{"example.com/app/internal/notes/internal/infra", "infra", parts{}},
		{"example.com/app/internal/notes/internal/add/form", "form", parts{}},
		{"example.com/app/internal/platform", "platform", parts{contract: true, platform: true}},
		{"example.com/app/internal/platform/clock", "clock", parts{contract: true, platform: true}},
		{"example.com/app/internal/platformer", "platformer", parts{contract: true}},
		{"example.com/app/pkg/markdown", "markdown", parts{contract: true}},
		{"internal/notes/internal/domain", "domain", parts{domain: true}},
		{"internal/notes/internal/add", "add", parts{slice: true}},
	} {
		pkg := types.NewPackage(c.path, c.name)
		got := parts{layout.IsMain(pkg), layout.IsContract(pkg), layout.IsDomain(pkg), layout.IsSlice(pkg), layout.IsPlatform(pkg)}
		if got != c.want {
			t.Errorf("%s (package %s): %+v, want %+v", c.path, c.name, got, c.want)
		}
		if layout.IsDomainPath(c.path) != c.want.domain || layout.IsSlicePath(c.path) != c.want.slice {
			t.Errorf("%s: by its path alone, domain %t and slice %t, want %t and %t",
				c.path, layout.IsDomainPath(c.path), layout.IsSlicePath(c.path), c.want.domain, c.want.slice)
		}
	}
}

func TestATestIsAFileNamedForOne(t *testing.T) {
	fset := token.NewFileSet()
	for name, want := range map[string]bool{
		"add_test.go":         true,
		"add.go":              false,
		"testing.go":          false,
		"add_test_windows.go": false,
	} {
		f, err := parser.ParseFile(fset, name, "package add\n", parser.PackageClauseOnly)
		if err != nil {
			t.Fatal(err)
		}
		if got := layout.IsTest(fset, f); got != want {
			t.Errorf("IsTest(%s) = %t, want %t", name, got, want)
		}
	}
}

// WHY: go/analysis wants a nil result from an analyzer that declares no
// result type, and the check's error as it is.
func TestRunGivesNoResultAndTheChecksError(t *testing.T) {
	broken := errors.New("broken")
	for _, want := range []error{nil, broken} {
		result, err := layout.Run(func(*analysis.Pass) error { return want })(&analysis.Pass{Files: []*ast.File{}})
		if result != nil || !errors.Is(err, want) {
			t.Errorf("Run with a check returning %v = (%v, %v), want (nil, %v)", want, result, err, want)
		}
	}
}
