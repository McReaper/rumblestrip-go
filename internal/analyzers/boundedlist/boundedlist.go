// Package boundedlist reports an operation that returns a list without a
// limit (criterion S8): a caller, or an agent in a loop, gets every row,
// however many there are.
package boundedlist

import (
	"go/token"
	"go/types"
	"reflect"
	"regexp"

	"github.com/McReaper/rumblestrip-go/internal/analyzers/layout"
	"golang.org/x/tools/go/analysis"
)

// New returns the analyzer.
func New() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "boundedlist",
		Doc:  "reports a slice whose Out holds a list while its Args has no op.Limit",
		Run:  layout.Run(run),
	}
}

var opPath = regexp.MustCompile(`(^|/)internal/platform/op$`)

// WHY: a slice is one operation: its Args are what the caller asks, its Out
// what it gets back (the template's convention, which the layout gate
// enforces); a list in Out is bounded only by a limit in Args.
func run(pass *analysis.Pass) error {
	if !layout.IsSlice(pass.Pkg) {
		return nil
	}
	out, ok := pass.Pkg.Scope().Lookup("Out").(*types.TypeName)
	if !ok {
		return nil
	}
	pos, path, found := listIn(out)
	if !found || hasLimit(pass.Pkg) {
		return nil
	}
	pass.Reportf(pos, "S8: %s is a list, and Args has no op.Limit: add Limit *op.Limit `json:\"limit,omitempty\"` "+
		"and read it with its Within, so no call returns every row. An app whose internal/platform/op has no "+
		"limit.go copies the template's", path)
	return nil
}

// WHY: the caller gets all of Out's JSON, so a list counts wherever it
// sits: Out itself, or a struct one of its fields holds. A finding names
// Out's own field, where the slice declares it.
func listIn(out *types.TypeName) (token.Pos, string, bool) {
	seen := map[types.Type]bool{out.Type(): true}
	if s, ok := out.Type().Underlying().(*types.Struct); ok {
		f, path, found := fieldList(s, "Out", seen)
		if !found {
			return token.NoPos, "", false
		}
		return f.Pos(), path, true
	}
	return out.Pos(), "Out", isList(out.Type())
}

// WHY: JSON shows exported fields only, but for one tagged "-", and an
// embedded struct's fields as its own; time.Time's unexported fields, say,
// are no list.
func fieldList(s *types.Struct, path string, seen map[types.Type]bool) (*types.Var, string, bool) {
	for i := range s.NumFields() {
		f := s.Field(i)
		if !f.Exported() && !f.Embedded() || reflect.StructTag(s.Tag(i)).Get("json") == "-" {
			continue
		}
		if p, found := list(f.Type(), path+"."+f.Name(), seen); found {
			return f, p, true
		}
	}
	return nil, "", false
}

func list(t types.Type, path string, seen map[types.Type]bool) (string, bool) {
	if p, ok := t.Underlying().(*types.Pointer); ok {
		t = p.Elem()
	}
	if seen[t] {
		return "", false
	}
	seen[t] = true
	if s, ok := t.Underlying().(*types.Struct); ok {
		_, p, found := fieldList(s, path, seen)
		return p, found
	}
	return path, isList(t)
}

// WHY: a []byte is one value in JSON, a base64 string, not a list.
func isList(t types.Type) bool {
	switch u := t.Underlying().(type) {
	case *types.Map:
		return true
	case *types.Slice:
		b, ok := u.Elem().Underlying().(*types.Basic)
		return !ok || b.Kind() != types.Byte
	}
	return false
}

// WHY: the platform's op.Limit is read through its Within, which holds it
// between 1 and a maximum; a bare integer named limit holds nothing. An app
// keeps its own copy of the platform, so its op.Limit is known by where it
// sits, not by the template's module.
func hasLimit(pkg *types.Package) bool {
	tn, ok := pkg.Scope().Lookup("Args").(*types.TypeName)
	if !ok {
		return false
	}
	s, ok := tn.Type().Underlying().(*types.Struct)
	if !ok {
		return false
	}
	for f := range s.Fields() {
		if isLimit(f.Type()) {
			return true
		}
	}
	return false
}

func isLimit(t types.Type) bool {
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Name() == "Limit" && n.Obj().Pkg() != nil && opPath.MatchString(n.Obj().Pkg().Path())
}
