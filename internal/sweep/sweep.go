// Package sweep checks what only the whole module shows: code only tests
// reach (criterion M5, where deadcode never reports a method), exported
// names their own package alone uses (M5), log messages written in two
// places (M7, the unique EventId of .NET), and a rule of the domain copied
// outside it (M4), which golangci-lint's dupl, one package at a time, never
// sees.
package sweep

import (
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/McReaper/rumblestrip-go/internal/platform/files"
	"github.com/McReaper/rumblestrip-go/internal/platform/finding"
	"github.com/McReaper/rumblestrip-go/internal/platform/parallel"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// Finding is one rule the module breaks: what every gate finds.
type Finding = finding.Finding

// Check loads the module at dir, its tests included, once for each system
// it is built for, and returns what it breaks on all of them, each file
// named from dir.
func Check(dir string, systems []string) ([]Finding, error) {
	if len(systems) == 0 {
		return nil, errors.New("load packages: no system to build the code for")
	}
	loads := parallel.Map(systems, len(systems), func(goos string) loaded { return load(dir, goos) })
	all := make([][]*packages.Package, 0, len(loads))
	for _, l := range loads {
		if l.err != nil {
			return nil, l.err
		}
		all = append(all, l.pkgs)
	}
	copies, err := domainCopies(dir, all)
	if err != nil {
		return nil, err
	}
	m := newModel(all)
	out := m.onlyTests()
	out = append(out, m.overExported()...)
	out = append(out, m.duplicateMessages()...)
	out = append(out, copies...)
	for i, f := range out {
		if rel, ok := files.Rel(dir, f.File); ok {
			out[i].File = rel
		}
	}
	return out, nil
}

type loaded struct {
	pkgs []*packages.Package
	err  error
}

func load(dir, goos string) loaded {
	cfg := &packages.Config{
		Mode:  packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedModule,
		Dir:   dir,
		Tests: true,
		Env:   append(os.Environ(), run.NoWorkspace, "GOOS="+goos),
	}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return loaded{err: fmt.Errorf("load packages for %s: %w", goos, err)}
	}
	if n := packages.PrintErrors(pkgs); n > 0 {
		return loaded{err: fmt.Errorf("load packages for %s: %d errors", goos, n)}
	}
	return loaded{pkgs: pkgs}
}

type use struct {
	pkg  string
	test bool
}

// WHY: each system's load type-checks the module anew, so one declaration
// is a different object in each, and a function only Windows code calls is
// reached on Windows alone. The model keys each declaration by its package
// and name, and counts the uses every system's code makes. A log message's
// places are kept per load: no binary holds a Linux file and a Windows one.
type model struct {
	decls     map[string][]decl
	uses      map[string][]use
	ifaceSeen map[string]bool
	messages  []map[string][]token.Position
}

// WHY: a name declared in a Linux file and again in a Windows one is one
// declaration with two homes.
type decl struct {
	obj types.Object
	at  token.Position
}

func newModel(loads [][]*packages.Package) *model {
	m := &model{decls: map[string][]decl{}, uses: map[string][]use{}, ifaceSeen: map[string]bool{}}
	for _, pkgs := range loads {
		m.messages = append(m.messages, map[string][]token.Position{})
		packages.Visit(pkgs, nil, func(p *packages.Package) {
			if p.Module != nil && p.Module.Main && p.TypesInfo != nil {
				m.read(p)
			}
		})
	}
	return m
}

func (m *model) read(p *packages.Package) {
	for _, f := range p.Syntax {
		test := strings.HasSuffix(p.Fset.File(f.Pos()).Name(), "_test.go")
		if !test && !isTestVariant(p) {
			m.declare(p, f)
			m.collectMessages(p, f)
		}
		m.collectUses(p, f, test)
	}
	if !isTestVariant(p) {
		m.collectInterfaces(p)
	}
}

// WHY: with Tests set, go/packages loads a package twice, plain and with
// its in-package tests; its declarations are counted from the plain one.
func isTestVariant(p *packages.Package) bool {
	return strings.Contains(p.ID, " [") || strings.HasSuffix(p.PkgPath, "_test") || strings.HasSuffix(p.PkgPath, ".test")
}

func (m *model) declare(p *packages.Package, f *ast.File) {
	for id, obj := range p.TypesInfo.Defs {
		if obj != nil && id.Pos() >= f.Pos() && id.Pos() <= f.End() {
			m.add(keyOf(obj), decl{obj, p.Fset.Position(id.Pos())})
		}
	}
}

// WHY: a file every system builds declares its names once for each.
func (m *model) add(k string, d decl) {
	if k != "" && !slices.ContainsFunc(m.decls[k], func(o decl) bool { return o.at == d.at }) {
		m.decls[k] = append(m.decls[k], d)
	}
}

func (m *model) collectUses(p *packages.Package, f *ast.File, test bool) {
	for id, obj := range p.TypesInfo.Uses {
		if k := keyOf(obj); k != "" && id.Pos() >= f.Pos() && id.Pos() <= f.End() {
			m.uses[k] = append(m.uses[k], use{pkg: p.PkgPath, test: test || isTestVariant(p) && strings.HasSuffix(p.PkgPath, "_test")})
		}
	}
}

// WHY: a declaration's package and name, its receiver's for a method, stay
// the same in every system's load. Only top-level names and methods are
// declarations sweep judges.
func keyOf(obj types.Object) string {
	obj = origin(obj)
	switch {
	case obj.Pkg() == nil:
		return ""
	case isMethod(obj):
		return obj.Pkg().Path() + " " + qualified(obj)
	case isTopLevel(obj):
		return obj.Pkg().Path() + " " + obj.Name()
	}
	return ""
}

func (m *model) collectInterfaces(p *packages.Package) {
	for _, sel := range p.TypesInfo.Selections {
		if types.IsInterface(sel.Recv()) {
			m.ifaceSeen[sel.Obj().Name()] = true
		}
	}
	for _, tv := range p.TypesInfo.Types {
		markInterfaceMethods(tv.Type, m.ifaceSeen)
	}
}

func markInterfaceMethods(t types.Type, seen map[string]bool) {
	iface, ok := t.Underlying().(*types.Interface)
	if !ok {
		return
	}
	for f := range iface.Methods() {
		seen[f.Name()] = true
	}
}

// WHY: generic functions and methods of generic types are used through
// their instances; the declared object is their origin.
func origin(obj types.Object) types.Object {
	switch o := obj.(type) {
	case *types.Func:
		return o.Origin()
	case *types.Var:
		return o.Origin()
	}
	return obj
}

func isTopLevel(obj types.Object) bool {
	return obj.Parent() != nil && obj.Parent() == obj.Pkg().Scope()
}

func isMethod(obj types.Object) bool {
	fn, ok := obj.(*types.Func)
	return ok && fn.Signature().Recv() != nil
}
