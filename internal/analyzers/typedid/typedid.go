// Package typedid reports identifiers held in a bare string or integer in a
// module's domain (criterion E4): with every id a string, a note id passes
// where a user id was meant and nothing notices. An id held in a pointer,
// slice, array or map counts too. A Parse function's parameters are exempt:
// they are the raw input it checks.
package typedid

import (
	"go/ast"
	"go/types"
	"regexp"

	"github.com/McReaper/rumblestrip-go/internal/analyzers/layout"
	"golang.org/x/tools/go/analysis"
)

// New returns the analyzer.
func New() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "typedid",
		Doc:  "reports ids of a bare string or integer type in a module's domain",
		Run:  layout.Run(run),
	}
}

var (
	idName    = regexp.MustCompile(`^(id|ID)$|[a-z0-9](ID|Id)$`)
	idsName   = regexp.MustCompile(`^(ids|IDs)$|[a-z0-9](ID|Id)s$`)
	byID      = regexp.MustCompile(`By[A-Za-z0-9]*(ID|Id)s?$`)
	parseName = regexp.MustCompile(`^[Pp]arse([A-Z]|$)`)
)

func run(pass *analysis.Pass) error {
	if !layout.IsDomain(pass.Pkg) {
		return nil
	}
	for _, f := range pass.Files {
		if !layout.IsTest(pass.Fset, f) {
			ast.Inspect(f, checker{pass: pass, inputs: map[*ast.FieldList]bool{}}.visit)
		}
	}
	return nil
}

// WHY: a Parse function's parameters are the raw input it checks, so
// inputs holds them, per file, to be left alone.
type checker struct {
	pass   *analysis.Pass
	inputs map[*ast.FieldList]bool
}

func (c checker) visit(n ast.Node) bool {
	switch n := n.(type) {
	case *ast.FuncDecl:
		if parseName.MatchString(n.Name.Name) {
			c.inputs[n.Type.Params] = true
		}
	case *ast.FieldList:
		if !c.inputs[n] {
			c.fields(n)
		}
	}
	return true
}

func (c checker) fields(fl *ast.FieldList) {
	for _, field := range fl.List {
		t := c.pass.TypesInfo.TypeOf(field.Type)
		for _, name := range field.Names {
			c.name(name, t)
		}
	}
}

// WHY: a plural name holds ids only in a slice, array, map or pointer.
// NumIDs int is a count.
func (c checker) name(name *ast.Ident, t types.Type) {
	plural := idsName.MatchString(name.Name)
	if !plural && !idName.MatchString(name.Name) {
		return
	}
	b, held := bare(t, !byID.MatchString(name.Name))
	if b == nil || plural && !held {
		return
	}
	verb := "is"
	if held {
		verb = "holds"
	}
	c.pass.Reportf(name.Pos(), "E4: %s %s a bare %s: give ids a type of their own (type NoteID string) "+
		"so ids of different things can't be swapped", name.Name, verb, b.Name())
}

// WHY: an id hides in a pointer, slice, array or map as well. A map holds
// its ids in its keys, and in its values too unless values is false:
// TitleByID's and TitleByNoteID's ids are their keys, their titles aren't.
func bare(t types.Type, values bool) (b *types.Basic, held bool) {
	switch t := types.Unalias(t).(type) {
	case *types.Basic:
		if t.Info()&(types.IsString|types.IsInteger) != 0 {
			return t, false
		}
	case *types.Map:
		if b, held := inside(t.Key(), values); b != nil || !values {
			return b, held
		}
		return inside(t.Elem(), values)
	case interface{ Elem() types.Type }:
		return inside(t.Elem(), values)
	}
	return nil, false
}

func inside(t types.Type, values bool) (*types.Basic, bool) {
	b, _ := bare(t, values)
	return b, b != nil
}
