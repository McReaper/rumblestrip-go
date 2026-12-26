// Package testassert reports tests that can only fail on an error or a nil
// (criterion M6): a test whose every failure sits under `if err != nil` or
// `if x == nil` checks that the code ran, not what it did.
//
// A failure is a call to Error, Errorf, Fatal, Fatalf, Fail or FailNow on a
// test's T, or on a testing.TB, B or F. A call of the same package that
// gets the T, or a value holding it (a fixture), counts when that
// function's body holds such a check, followed as deep as it goes; an
// empty helper is none. Passing the T to another package's function
// (rapid.Check) counts, since its body isn't visible here.
package testassert

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/analyzers/layout"
	"golang.org/x/tools/go/analysis"
)

// New returns the analyzer.
func New() *analysis.Analyzer {
	return &analysis.Analyzer{
		Name: "testassert",
		Doc:  "reports tests that can only fail on an error or a nil",
		Run:  layout.Run(run),
	}
}

func run(pass *analysis.Pass) error {
	c := &checker{pass: pass, decls: map[*types.Func]*ast.FuncDecl{}, visiting: map[*ast.FuncDecl]bool{}}
	for _, f := range pass.Files {
		for _, d := range f.Decls {
			c.add(d)
		}
	}
	for _, f := range pass.Files {
		if layout.IsTest(pass.Fset, f) {
			c.checkFile(f)
		}
	}
	return nil
}

// WHY: a call that passes the T is followed into the helper it calls, so
// the checker holds every function the package declares.
type checker struct {
	pass     *analysis.Pass
	decls    map[*types.Func]*ast.FuncDecl
	visiting map[*ast.FuncDecl]bool
}

func (c *checker) add(d ast.Decl) {
	fn, ok := d.(*ast.FuncDecl)
	if !ok || fn.Body == nil {
		return
	}
	if obj, ok := c.pass.TypesInfo.Defs[fn.Name].(*types.Func); ok {
		c.decls[obj] = fn
	}
}

func (c *checker) checkFile(f *ast.File) {
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if ok && isTest(c.pass, fn) && !c.checksSomething(fn.Body) {
			c.pass.Reportf(fn.Pos(), "M6: %s only fails on an error or a nil: assert what the code returned "+
				"(compare with cmp.Diff, or check a field)", fn.Name.Name)
		}
	}
}

func isFailureMethod(name string) bool {
	switch name {
	case "Error", "Errorf", "Fatal", "Fatalf", "Fail", "FailNow":
		return true
	}
	return false
}

func isTest(pass *analysis.Pass, fn *ast.FuncDecl) bool {
	params := fn.Type.Params.List
	return fn.Recv == nil && fn.Body != nil && strings.HasPrefix(fn.Name.Name, "Test") &&
		len(params) == 1 && len(params[0].Names) <= 1 && isT(pass.TypesInfo.TypeOf(params[0].Type))
}

func (c *checker) checksSomething(body *ast.BlockStmt) bool {
	var parents []ast.Node
	checked := false
	ast.Inspect(body, func(n ast.Node) bool {
		switch {
		case checked:
			return false
		case n == nil:
			parents = parents[:len(parents)-1]
			return false
		}
		if call, ok := n.(*ast.CallExpr); ok {
			checked = c.asserts(call, parents)
		}
		parents = append(parents, n)
		return true
	})
	return checked
}

func (c *checker) asserts(call *ast.CallExpr, parents []ast.Node) bool {
	switch {
	case isFailure(c.pass, call):
		return !underNilCheck(c.pass, parents, call)
	case !c.handsT(call):
		return false
	}
	return c.helperChecks(call)
}

// WHY: a fixture that keeps the T fails through it, so a call on one, or
// one handed over, is followed like a call that passes the T.
func (c *checker) handsT(call *ast.CallExpr) bool {
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok && holdsT(c.pass.TypesInfo.TypeOf(sel.X)) {
		return true
	}
	return slices.ContainsFunc(call.Args, func(a ast.Expr) bool { return holdsT(c.pass.TypesInfo.TypeOf(a)) })
}

// WHY: a helper of the test's own package shows its body, so the T it gets
// counts only if that body checks something. A call whose body can't be
// read here, another package's or a func value's, counts when it gets the
// T itself: a method of the T, like Run or Log, asserts nothing, unless it
// runs a function of the package that does.
func (c *checker) helperChecks(call *ast.CallExpr) bool {
	if decl, ok := c.decls[funcNamed(c.pass.TypesInfo, call.Fun)]; ok {
		return c.bodyChecks(decl)
	}
	return passesT(c.pass, call) || c.runsAChecker(call)
}

// WHY: t.Run("v", testValue) runs a function of the package as a subtest,
// so its body checks for the test.
func (c *checker) runsAChecker(call *ast.CallExpr) bool {
	for _, a := range call.Args {
		if decl, ok := c.decls[funcNamed(c.pass.TypesInfo, a)]; ok && c.bodyChecks(decl) {
			return true
		}
	}
	return false
}

// WHY: a function is named by an identifier, or by a selector for a method
// or another package's function; a generic one is known by its origin.
func funcNamed(info *types.Info, e ast.Expr) *types.Func {
	var id *ast.Ident
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		id = x
	case *ast.SelectorExpr:
		id = x.Sel
	case *ast.IndexExpr:
		return funcNamed(info, x.X)
	case *ast.IndexListExpr:
		return funcNamed(info, x.X)
	}
	if fn, ok := info.Uses[id].(*types.Func); ok {
		return fn.Origin()
	}
	return nil
}

func (c *checker) bodyChecks(decl *ast.FuncDecl) bool {
	if c.visiting[decl] {
		return false
	}
	c.visiting[decl] = true
	defer delete(c.visiting, decl)
	return c.checksSomething(decl.Body)
}

// WHY: a failure method is the T's own, or promoted from the T, the TB or
// testing's common that a fixture embeds: its receiver tells.
func isFailure(pass *analysis.Pass, call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || !isFailureMethod(sel.Sel.Name) {
		return false
	}
	fn, ok := pass.TypesInfo.Uses[sel.Sel].(*types.Func)
	return ok && fn.Signature().Recv() != nil && isT(fn.Signature().Recv().Type())
}

func passesT(pass *analysis.Pass, call *ast.CallExpr) bool {
	for _, a := range call.Args {
		if isT(pass.TypesInfo.TypeOf(a)) {
			return true
		}
	}
	return false
}

// WHY: a T from any package (rapid.T too), and testing's TB, B and F, all
// fail a test, through the methods of testing's common.
func isT(t types.Type) bool {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := t.(*types.Named)
	if !ok {
		return false
	}
	switch n.Obj().Name() {
	case "T":
		return true
	case "TB", "B", "F", "common":
		return n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "testing"
	}
	return false
}

func holdsT(t types.Type) bool {
	switch {
	case t == nil:
		return false
	case isT(t):
		return true
	}
	if p, ok := t.Underlying().(*types.Pointer); ok {
		t = p.Elem()
	}
	s, ok := t.Underlying().(*types.Struct)
	if !ok {
		return false
	}
	for f := range s.Fields() {
		if isT(f.Type()) {
			return true
		}
	}
	return false
}

func underNilCheck(pass *analysis.Pass, parents []ast.Node, call *ast.CallExpr) bool {
	for _, p := range slices.Backward(parents) {
		if s, ok := p.(*ast.IfStmt); ok && call.Pos() >= s.Body.Pos() && call.End() <= s.Body.End() {
			return isNilComparison(pass, s.Cond)
		}
	}
	return false
}

func isNilComparison(pass *analysis.Pass, cond ast.Expr) bool {
	b, ok := cond.(*ast.BinaryExpr)
	if !ok {
		return false
	}
	other := b.X
	switch {
	case isNil(pass, b.Y):
	case isNil(pass, b.X):
		other = b.Y
	default:
		return false
	}
	return b.Op == token.NEQ && isError(pass, other) || !isError(pass, other) && (b.Op == token.EQL || b.Op == token.NEQ)
}

func isNil(pass *analysis.Pass, e ast.Expr) bool {
	tv, ok := pass.TypesInfo.Types[e]
	return ok && tv.IsNil()
}

func isError(pass *analysis.Pass, e ast.Expr) bool {
	t := pass.TypesInfo.TypeOf(e)
	return t != nil && types.Identical(t, types.Universe.Lookup("error").Type())
}
