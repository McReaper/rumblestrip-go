// Package domainconv reports a domain type built outside the domain
// (criterion E4): domain.NoteID(s) skips the domain's Parse function, so a
// value no rule checked enters the model. So do a literal given a domain
// type, domain.Note{ID: "x"}, a concatenation, n.ID + "/x", and a generic
// function that converts a raw value it is given, conv[domain.NoteID](s).
// Comparisons and lookups build nothing. Inside the domain, and in tests,
// conversions are free.
package domainconv

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"regexp"

	"github.com/McReaper/rumblestrip-go/internal/analyzers/layout"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/types/typeutil"
)

// New returns the analyzer.
func New() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "domainconv",
		Doc:  "reports a domain type built outside the domain",
		Run:  layout.Run(run),
	}
}

func run(pass *analysis.Pass) error {
	if layout.IsDomain(pass.Pkg) {
		return nil
	}
	for _, f := range pass.Files {
		if !layout.IsTest(pass.Fset, f) {
			ast.Inspect(f, checker{pass: pass, marks: map[ast.Expr]mark{}}.visit)
		}
	}
	return nil
}

// WHY: where an expression sits decides whether it builds a stored value.
// A read (id == "x", m["x"], slices.Contains(ids, "x"), len(id+"x"))
// builds none. An operand or the inside of a paren is judged with the
// whole around it. A store (m["x"] = v) keeps its key.
type mark uint8

const (
	read mark = 1 << iota
	operand
	inner
	stored
)

type checker struct {
	pass  *analysis.Pass
	marks map[ast.Expr]mark
}

var lookups = regexp.MustCompile(`^(delete|len|slices\.(Contains|Index|BinarySearch))$`)

func (c checker) visit(n ast.Node) bool {
	c.markChildren(n)
	switch n := n.(type) {
	case *ast.CallExpr:
		c.call(n)
	case *ast.BinaryExpr:
		if !c.concat(n) {
			c.literal(n)
		}
	case *ast.AssignStmt:
		c.assign(n)
	case *ast.Ident:
		c.instance(n)
		c.literal(n)
	case ast.Expr:
		c.literal(n)
	}
	return true
}

func (c checker) markChildren(n ast.Node) {
	switch n := n.(type) {
	case *ast.BinaryExpr:
		c.mark(operand, n.X, n.Y)
		if comparison(n.Op) {
			c.mark(read, n.X, n.Y)
		}
	case *ast.UnaryExpr:
		c.mark(operand, n.X)
	case *ast.ParenExpr:
		c.mark(inner|c.marks[n]&read, n.X)
	case *ast.CaseClause:
		c.mark(read, n.List...)
	case *ast.IncDecStmt:
		c.mark(stored, n.X)
	case *ast.IndexExpr:
		c.index(n)
	}
}

func (c checker) mark(m mark, es ...ast.Expr) {
	for _, e := range es {
		c.marks[e] |= m
	}
}

func comparison(op token.Token) bool {
	return op == token.EQL || op == token.NEQ || op == token.LSS || op == token.LEQ || op == token.GTR || op == token.GEQ
}

func (c checker) index(ix *ast.IndexExpr) {
	t := c.pass.TypesInfo.TypeOf(ix.X)
	if t == nil || c.marks[ix]&stored != 0 {
		return
	}
	if _, ok := t.Underlying().(*types.Map); ok {
		c.mark(read, ix.Index)
	}
}

func (c checker) call(call *ast.CallExpr) {
	if lookups.MatchString(calleeName(c.pass.TypesInfo, call)) {
		c.mark(read, call.Args...)
	}
	tv, ok := c.pass.TypesInfo.Types[call.Fun]
	if !ok || !tv.IsType() || len(call.Args) != 1 {
		return
	}
	if named, ok := domainType(tv.Type); ok {
		c.report(call.Pos(), named, "by conversion")
		c.mark(operand, call.Args[0])
	}
}

func calleeName(info *types.Info, call *ast.CallExpr) string {
	obj := typeutil.Callee(info, call)
	switch {
	case obj == nil:
		return ""
	case obj.Pkg() == nil:
		return obj.Name()
	}
	return obj.Pkg().Path() + "." + obj.Name()
}

// WHY: n.ID += "/x" builds a NoteID from raw text, where n.Count += 1
// only counts.
func (c checker) assign(n *ast.AssignStmt) {
	c.mark(stored, n.Lhs...)
	if n.Tok == token.ADD_ASSIGN {
		c.concatenated(n.Pos(), c.pass.TypesInfo.TypeOf(n.Lhs[0]))
	}
	if n.Tok != token.ASSIGN && n.Tok != token.DEFINE {
		c.mark(operand, n.Rhs...)
	}
}

// WHY: n.ID + "/../x" joins a checked value and raw text into a value no
// Parse checked, where n.Count + 1 is arithmetic.
func (c checker) concat(b *ast.BinaryExpr) bool {
	if b.Op != token.ADD || c.marks[b]&(read|operand) != 0 {
		return false
	}
	return c.concatenated(b.Pos(), c.pass.TypesInfo.TypeOf(b))
}

func (c checker) concatenated(pos token.Pos, t types.Type) bool {
	named, ok := domainType(t)
	if !ok {
		return false
	}
	if b, ok := named.Underlying().(*types.Basic); !ok || b.Info()&types.IsString == 0 {
		return false
	}
	c.report(pos, named, "by concatenation")
	return true
}

func (c checker) literal(e ast.Expr) {
	tv, ok := c.pass.TypesInfo.Types[e]
	if !ok || c.marks[e] != 0 || tv.Value == nil || isZero(tv.Value) || !raw(c.pass.TypesInfo, e) {
		return
	}
	named, ok := domainType(tv.Type)
	if ok && !boolean(named) {
		c.report(e.Pos(), named, "from a literal")
	}
}

// WHY: no Parse can refuse true or false, so a bool literal skips nothing.
func boolean(named *types.Named) bool {
	b, ok := named.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsBoolean != 0
}

func (c checker) report(pos token.Pos, named *types.Named, how string) {
	name := named.Obj().Name()
	c.pass.Reportf(pos, "E4: %s is built %s outside the domain: call the domain's Parse%s "+
		"so the value is checked (add it to the domain if it has none)", name, how, name)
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
