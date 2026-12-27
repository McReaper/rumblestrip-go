package mutesting

import (
	"go/ast"
	"go/token"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// LeftOut returns the `if` statements of f whose block runs only when a
// call fails: an `if err != nil` whose one return passes the error on, as
// is or wrapped in words, and the nil check right after it on a value the
// same call returned.
//
// WHY: only a failing call runs such a block, or nothing does: nilaway
// asks for the nil check (ADR 4). Mutation and the spec's reach both
// leave these out, and no others. A return that decides, like a sentinel
// error or nil, is behaviour for both, as is a rule in the condition,
// like `tooMany(n) || err != nil`.
func LeftOut(f *ast.File) []*ast.IfStmt {
	var out []*ast.IfStmt
	ast.Inspect(f, func(n ast.Node) bool {
		list := statements(n)
		for i := range list {
			if s := leftOut(list[:i+1]); s != nil {
				out = append(out, s)
			}
		}
		return true
	})
	return out
}

// CarriesErr reports whether s is an `if err != nil` whose one return
// hands err back, yet LeftOut keeps it: a call or a code beside err, or a
// format that doesn't wrap it with %w.
//
// WHY: such a return most often only meant to pass the error on. Mutation
// and the spec count it as a decision, so the spec says how to pass it on.
func CarriesErr(s *ast.IfStmt) bool {
	r := errCheck(s)
	return r != nil && !errReturn(s) && slices.ContainsFunc(r.Results, func(e ast.Expr) bool {
		return holds(e, func(n ast.Node) bool { return name(n) == "err" })
	})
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
	for _, s := range LeftOut(f) {
		lines[fset.Position(s.Body.List[0].Pos()).Line] = true
	}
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

// WHY: two checks are left out when they end a list: the error's, and
// the nil check's right after it.
func leftOut(list []ast.Stmt) *ast.IfStmt {
	s, ok := list[len(list)-1].(*ast.IfStmt)
	if !ok || !errReturn(s) && !nilAfterError(list[:len(list)-1], s) {
		return nil
	}
	return s
}

// WHY: a return that passes the error on, as is or wrapped in words.
// One that answers a sentinel error, a code or another call's result
// makes a decision, behaviour.
func errReturn(s *ast.IfStmt) bool {
	r := errCheck(s)
	if r == nil || len(r.Results) == 0 {
		return false
	}
	switch last := r.Results[len(r.Results)-1].(type) {
	case *ast.Ident:
		return last.Name == "err"
	case *ast.CallExpr:
		if isErrorf(last.Fun) {
			return errorfWrapsErr(last.Args)
		}
		return onlyWords(last.Args)
	}
	return false
}

func isErrorf(fun ast.Expr) bool {
	s, ok := fun.(*ast.SelectorExpr)
	return ok && name(s.X) == "fmt" && s.Sel.Name == "Errorf"
}

// WHY: the format's one %w takes err, and its other arguments only name
// values: a call among them, or a sentinel under the %w, decides.
func errorfWrapsErr(args []ast.Expr) bool {
	if len(args) < 2 {
		return false
	}
	format, _ := stringLit(args[0])
	at := wrapVerb(format)
	return at >= 0 && at+1 < len(args) && name(args[at+1]) == "err" && !slices.ContainsFunc(args[1:], hasCall)
}

var verb = regexp.MustCompile(`%[^a-zA-Z%]*[a-zA-Z%]`)

// WHY: the index of the argument the one %w takes, or -1. A format that
// picks its arguments with [n] or * is too clever to judge.
func wrapVerb(format string) int {
	at, n := -1, 0
	for _, v := range verb.FindAllString(format, -1) {
		switch {
		case strings.HasSuffix(v, "%"):
			continue
		case strings.ContainsAny(v, "[*"), strings.HasSuffix(v, "w") && at >= 0:
			return -1
		case strings.HasSuffix(v, "w"):
			at = n
		}
		n++
	}
	return at
}

// WHY: a wrap like `errors.Wrap(err, "open")` adds words, but a number
// like 404 is a code, a decision.
func onlyWords(args []ast.Expr) bool {
	errs := 0
	for _, a := range args {
		if name(a) == "err" {
			errs++
		} else if _, ok := stringLit(a); !ok {
			return false
		}
	}
	return errs == 1
}

func stringLit(e ast.Expr) (string, bool) {
	b, ok := e.(*ast.BasicLit)
	if !ok || b.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(b.Value)
	return s, err == nil
}

func hasCall(e ast.Expr) bool {
	return holds(e, func(n ast.Node) bool {
		_, call := n.(*ast.CallExpr)
		return call
	})
}

func holds(e ast.Expr, match func(ast.Node) bool) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		found = found || match(n)
		return !found
	})
	return found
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

func name(e ast.Node) string {
	if id, ok := e.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}
