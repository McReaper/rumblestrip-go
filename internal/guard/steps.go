package guard

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/spec"
)

// WHY: a step decides what its scenario checks: "it is refused with …"
// means whatever its function tests. A change to the steps is the owner's,
// like a change to a scenario, and reads as the phrases it changes.
func stepChanges(dir string, files []File) []Finding {
	var out []Finding
	for _, f := range files {
		if isStep(f.Path) || f.OldPath != "" && isStep(f.OldPath) {
			out = append(out, stepFile(dir, f)...)
		}
	}
	return out
}

func isStep(p string) bool {
	return strings.HasPrefix(p, spec.Dir+"/") && path.Ext(p) != ".feature"
}

func stepFile(dir string, f File) []Finding {
	if f.Status != 'D' && path.Ext(f.Path) == ".go" {
		if fs, ok := phraseChanges(dir, f); ok {
			return fs
		}
	}
	return []Finding{stepFinding(f.Path, 0, "the spec's steps "+statusWord(f.Status)+", "+f.Path)}
}

func stepFinding(file string, line int, subject string) Finding {
	return Finding{
		Rule: "protected-steps", Criterion: "T2", File: file, Line: line, Subject: subject,
		Fix: "a step decides what its scenario checks, so the owner approves it like the scenario",
	}
}

// WHY: each line the change adds is in a step's binding, in the function a
// binding names, or in code the steps share, which changes them all.
func phraseChanges(dir string, f File) ([]Finding, bool) {
	steps, ok := readSteps(dir, f.Path)
	if !ok {
		return nil, false
	}
	var out []Finding
	shared := 0
	for _, l := range f.Added {
		hit := steps.at(l.N)
		if len(hit) == 0 && shared == 0 {
			shared = l.N
		}
		for _, b := range hit {
			out = appendNew(out, stepFinding(f.Path, b.line, "the step `"+b.phrase+"` changes"))
		}
	}
	if shared > 0 {
		out = append(out, stepFinding(f.Path, shared, "code the spec's steps share changes, in "+f.Path))
	}
	return out, true
}

func appendNew(out []Finding, f Finding) []Finding {
	if slices.Contains(out, f) {
		return out
	}
	return append(out, f)
}

// WHY: a file that doesn't parse is the compiler's to report; the guard
// then holds the whole file for the owner.
func readSteps(dir, file string) (s stepSet, ok bool) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return stepSet{}, false
	}
	defer func() { ok = root.Close() == nil && ok }()
	src, err := root.ReadFile(file)
	if err != nil {
		return stepSet{}, false
	}
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, file, src, parser.SkipObjectResolution)
	if err != nil {
		return stepSet{}, false
	}
	return stepsOf(fset, parsed), true
}

// WHY: an inline handler's lines are the binding's own, from line to end.
type binding struct {
	phrase    string
	line, end int
	handler   string
}

type stepSet struct {
	bindings []binding
	funcs    map[string][2]int
}

// WHY: a line in a binding changes that step; one in a function changes
// the steps bound to it, and none if no step is.
func (s stepSet) at(n int) []binding {
	var out []binding
	for _, b := range s.bindings {
		if b.line <= n && n <= b.end {
			out = append(out, b)
		}
	}
	if len(out) > 0 {
		return out
	}
	for name, r := range s.funcs {
		if r[0] <= n && n <= r[1] {
			return s.handledBy(name)
		}
	}
	return nil
}

func (s stepSet) handledBy(name string) []binding {
	var out []binding
	for _, b := range s.bindings {
		if b.handler == name {
			out = append(out, b)
		}
	}
	return out
}

func stepsOf(fset *token.FileSet, file *ast.File) stepSet {
	s := stepSet{funcs: map[string][2]int{}}
	for _, d := range file.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok {
			s.funcs[fn.Name.Name] = [2]int{fset.Position(fn.Pos()).Line, fset.Position(fn.End()).Line}
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if b, ok := bindingOf(fset, n); ok {
			s.bindings = append(s.bindings, b)
		}
		return true
	})
	return s
}

// WHY: godog binds a step with sc.Step(pattern, handler): a method, a
// function, or a function literal.
func bindingOf(fset *token.FileSet, n ast.Node) (binding, bool) {
	call, ok := n.(*ast.CallExpr)
	if !ok || len(call.Args) < 2 {
		return binding{}, false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	lit, isLit := call.Args[0].(*ast.BasicLit)
	if !ok || sel.Sel.Name != "Step" || !isLit || lit.Kind != token.STRING {
		return binding{}, false
	}
	pattern, err := strconv.Unquote(lit.Value)
	if err != nil {
		return binding{}, false
	}
	b := binding{phrase: phrase(pattern), line: fset.Position(call.Pos()).Line, end: fset.Position(call.End()).Line}
	switch h := call.Args[1].(type) {
	case *ast.SelectorExpr:
		b.handler = h.Sel.Name
	case *ast.Ident:
		b.handler = h.Name
	}
	return b, true
}

var capture = regexp.MustCompile(`\((?:[^()\\]|\\.)*\)`)

// WHY: the owner reads a step as the scenario says it, each value it
// takes an ellipsis, not as its regular expression.
func phrase(pattern string) string {
	return capture.ReplaceAllString(strings.TrimSuffix(strings.TrimPrefix(pattern, "^"), "$"), "…")
}
