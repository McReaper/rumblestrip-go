// Package domainconv reports a domain type built by conversion outside the
// domain (criterion E4): domain.NoteID(s) skips the domain's Parse function,
// so a value no rule checked enters the model. So does a literal given a
// domain type, domain.Note{ID: "x"}, and a generic function that makes its
// type parameter from nothing the caller gives it, conv[domain.NoteID](s).
// Inside the domain, and in tests, conversions are free.
package domainconv

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"iter"

	"github.com/McReaper/rumblestrip-go/internal/analyzers/layout"
	"golang.org/x/tools/go/analysis"
)

// New returns the analyzer.
func New() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "domainconv",
		Doc:  "reports a domain type built by conversion outside the domain",
		Run:  layout.Run(run),
	}
}

func run(pass *analysis.Pass) error {
	if layout.IsDomain(pass.Pkg) {
		return nil
	}
	for _, f := range pass.Files {
		if !layout.IsTest(pass.Fset, f) {
			ast.Inspect(f, checker{pass: pass, operands: map[ast.Expr]bool{}}.visit)
		}
	}
	return nil
}

// WHY: a constant in an operand, a switch case or a conversion already
// reported takes its type from the expression around it, not from the
// field, variable or parameter it fills. operands holds those, per file.
type checker struct {
	pass     *analysis.Pass
	operands map[ast.Expr]bool
}

func (c checker) visit(n ast.Node) bool {
	c.markOperands(n)
	switch n := n.(type) {
	case *ast.CallExpr:
		c.conversion(n)
		return true
	case *ast.Ident:
		c.instance(n)
	}
	if e, ok := n.(ast.Expr); ok && !c.operands[e] {
		c.literal(e)
	}
	return true
}

// WHY: id == "x", n.ID + "-copy" and n.Count += 1 work on a value the
// domain made: the literal alone builds nothing. And ("x") or -1 is
// reported once, as the whole.
func (c checker) markOperands(n ast.Node) {
	switch n := n.(type) {
	case *ast.BinaryExpr:
		c.mark(n.X, n.Y)
	case *ast.UnaryExpr:
		c.mark(n.X)
	case *ast.ParenExpr:
		c.mark(n.X)
	case *ast.CaseClause:
		c.mark(n.List...)
	case *ast.AssignStmt:
		if n.Tok != token.ASSIGN && n.Tok != token.DEFINE {
			c.mark(n.Rhs...)
		}
	}
}

func (c checker) mark(es ...ast.Expr) {
	for _, e := range es {
		c.operands[e] = true
	}
}

func (c checker) conversion(call *ast.CallExpr) {
	tv, ok := c.pass.TypesInfo.Types[call.Fun]
	if !ok || !tv.IsType() || len(call.Args) != 1 {
		return
	}
	if named, ok := domainType(tv.Type); ok {
		c.report(call.Pos(), named)
		c.mark(call.Args[0])
	}
}

// WHY: conv[T ~string](s string) T makes a T no parameter gave it, by a
// conversion no Parse checks. A constraint that lets no string convert,
// as in NewSet[T comparable](), makes none. And slices.Contains(ids, id)
// only passes along a value the domain made.
func (c checker) instance(id *ast.Ident) {
	inst, ok := c.pass.TypesInfo.Instances[id]
	fn, isFunc := c.pass.TypesInfo.Uses[id].(*types.Func)
	if !ok || !isFunc {
		return
	}
	sig := fn.Signature()
	for i := range inst.TypeArgs.Len() {
		named, ok := domainType(inst.TypeArgs.At(i))
		if ok && makes(sig, sig.TypeParams().At(i), named.Underlying()) {
			c.report(id.Pos(), named)
		}
	}
}

// WHY: base is the domain type's string or number, the raw value a
// conversion inside the function would start from.
func makes(sig *types.Signature, tp *types.TypeParam, base types.Type) bool {
	given := finder{tp: tp, seen: map[*types.TypeParam]bool{}}.tuple(sig.Params())
	return !given && types.ConvertibleTo(base, tp)
}

func (c checker) literal(e ast.Expr) {
	tv, ok := c.pass.TypesInfo.Types[e]
	if !ok || tv.Value == nil || isZero(tv.Value) || !raw(c.pass.TypesInfo, e) {
		return
	}
	if named, ok := domainType(tv.Type); ok {
		c.report(e.Pos(), named)
	}
}

func (c checker) report(pos token.Pos, named *types.Named) {
	c.pass.Reportf(pos, "E4: %s is built by conversion outside the domain: call the domain's Parse%s "+
		"so the value is checked (add it to the domain if it has none)", named.Obj().Name(), named.Obj().Name())
}

// WHY: type id = domain.NoteID makes id(s) a conversion to NoteID too.
func domainType(t types.Type) (*types.Named, bool) {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj().Pkg() == nil || !layout.IsDomain(named.Obj().Pkg()) {
		return nil, false
	}
	_, basic := named.Underlying().(*types.Basic)
	return named, basic
}

// WHY: a literal, or an untyped constant declared outside the domain,
// takes its type from where it is used: that is a conversion. A constant
// the domain declares, or one declared with a type, was built already.
func raw(info *types.Info, e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.BasicLit:
		return true
	case *ast.Ident:
		return rawConst(info.Uses[e])
	case *ast.SelectorExpr:
		return rawConst(info.Uses[e.Sel])
	case *ast.ParenExpr:
		return raw(info, e.X)
	case *ast.UnaryExpr:
		return raw(info, e.X)
	case *ast.BinaryExpr:
		return raw(info, e.X) && raw(info, e.Y)
	}
	return false
}

func rawConst(obj types.Object) bool {
	c, ok := obj.(*types.Const)
	if !ok {
		return false
	}
	b, ok := c.Type().(*types.Basic)
	return ok && b.Info()&types.IsUntyped != 0 && (c.Pkg() == nil || !layout.IsDomain(c.Pkg()))
}

// WHY: the zero value needs no conversion (var id domain.NoteID holds it),
// and return "", err is how a function that failed returns one.
func isZero(v constant.Value) bool {
	if v.Kind() == constant.String {
		return constant.StringVal(v) == ""
	}
	if v.Kind() == constant.Bool {
		return !constant.BoolVal(v)
	}
	return constant.Sign(v) == 0
}

// WHY: a parameter holds T however deep: []T, map[K]T, func() T, and S
// when S's constraint is ~[]T, as in first[S ~[]E, E ~string](s S) E.
type finder struct {
	tp   *types.TypeParam
	seen map[*types.TypeParam]bool
}

func (f finder) tuple(tuple *types.Tuple) bool {
	for v := range tuple.Variables() {
		if f.holds(v.Type()) {
			return true
		}
	}
	return false
}

func (f finder) holds(t types.Type) bool {
	switch t := types.Unalias(t).(type) {
	case *types.TypeParam:
		return f.typeParam(t)
	case *types.Map:
		return f.holds(t.Key()) || f.holds(t.Elem())
	case interface{ Elem() types.Type }:
		return f.holds(t.Elem())
	case *types.Signature:
		return f.tuple(t.Params()) || f.tuple(t.Results())
	case *types.Named:
		return f.any(t.TypeArgs().Types())
	case *types.Interface:
		return f.any(t.EmbeddedTypes())
	case *types.Union:
		return f.any(terms(t))
	}
	return false
}

func (f finder) typeParam(t *types.TypeParam) bool {
	if t == f.tp || f.seen[t] {
		return t == f.tp
	}
	f.seen[t] = true
	return f.holds(t.Constraint())
}

func (f finder) any(ts iter.Seq[types.Type]) bool {
	for t := range ts {
		if f.holds(t) {
			return true
		}
	}
	return false
}

func terms(u *types.Union) iter.Seq[types.Type] {
	return func(yield func(types.Type) bool) {
		for term := range u.Terms() {
			if !yield(term.Type()) {
				return
			}
		}
	}
}
