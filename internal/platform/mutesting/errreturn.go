package mutesting

import (
	"go/ast"
	"go/token"
)

// ErrCheck reports whether s is `if err != nil`, that condition alone,
// with no else and one return in its block.
//
// WHY: such a block runs only when a call fails (ADR 4). Mutation and the
// spec's reach both leave it out, so they share this one test. A rule in
// the condition, like `tooMany(n) || err != nil`, is behaviour.
func ErrCheck(s *ast.IfStmt) bool {
	return errCheck(s) != nil
}

func errCheck(s *ast.IfStmt) *ast.ReturnStmt {
	if comparedToNil(s.Cond, token.NEQ) != "err" {
		return nil
	}
	return soleReturn(s)
}

// WHY: go-mutesting's branch/if replaces a block's body, and reports the
// mutant at the first line it changed: the return's, not the if's.
func droppableReturns(fset *token.FileSet, f *ast.File) map[int]bool {
	lines := map[int]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		list := statements(n)
		for i := range list {
			if r := leftOut(list[:i+1]); r != nil {
				lines[fset.Position(r.Pos()).Line] = true
			}
		}
		return true
	})
	return lines
}

// WHY: the nil check must follow the error's check in the same list of
// statements. An `else if` is a list of one.
func statements(n ast.Node) []ast.Stmt {
	switch n := n.(type) {
	case *ast.BlockStmt:
		return n.List
	case *ast.CaseClause:
		return n.Body
	case *ast.CommClause:
		return n.Body
	case *ast.IfStmt:
		if e, ok := n.Else.(*ast.IfStmt); ok {
			return []ast.Stmt{e}
		}
	}
	return nil
}

// WHY: two returns are left out when they end a list: the error's, and
// the nil check's right after it.
func leftOut(list []ast.Stmt) *ast.ReturnStmt {
	s, ok := list[len(list)-1].(*ast.IfStmt)
	if !ok || !errReturn(s) && !nilAfterError(list[:len(list)-1], s) {
		return nil
	}
	return soleReturn(s)
}

// WHY: a return that passes the error on, as is or wrapped. One that
// answers a sentinel error or a value instead is a refusal, behaviour.
func errReturn(s *ast.IfStmt) bool {
	r := errCheck(s)
	if r == nil || len(r.Results) == 0 {
		return false
	}
	last := r.Results[len(r.Results)-1]
	if c, ok := last.(*ast.CallExpr); ok && len(c.Args) > 0 {
		last = c.Args[len(c.Args)-1]
	}
	return name(last) == "err"
}

// WHY: nilaway can't see that a call answers whenever its error is nil, so
// it asks for a check of the answer right after the error's (#128). No test
// can make the call answer nil without an error: like the error's return,
// that check's return is left out (ADR 4). It counts only right after
// `x, err := call` and its plain `if err != nil` block.
func nilAfterError(before []ast.Stmt, s *ast.IfStmt) bool {
	n := len(before)
	if n < 2 || s.Init != nil || soleReturn(s) == nil {
		return false
	}
	check, ok := before[n-1].(*ast.IfStmt)
	a, assigns := before[n-2].(*ast.AssignStmt)
	if !ok || !assigns || check.Init != nil || !errReturn(check) || len(a.Lhs) < 2 || len(a.Rhs) != 1 {
		return false
	}
	_, call := a.Rhs[0].(*ast.CallExpr)
	x := comparedToNil(s.Cond, token.EQL)
	return call && x != "" && name(a.Lhs[len(a.Lhs)-2]) == x && name(a.Lhs[len(a.Lhs)-1]) == "err"
}

func soleReturn(s *ast.IfStmt) *ast.ReturnStmt {
	if s.Else != nil || len(s.Body.List) != 1 {
		return nil
	}
	if r, ok := s.Body.List[0].(*ast.ReturnStmt); ok {
		return r
	}
	return nil
}

// WHY: both checks compare a bare name to nil, and nothing more.
func comparedToNil(cond ast.Expr, op token.Token) string {
	b, ok := cond.(*ast.BinaryExpr)
	if !ok || b.Op != op || name(b.Y) != "nil" {
		return ""
	}
	return name(b.X)
}

func name(e ast.Expr) string {
	if id, ok := e.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}
