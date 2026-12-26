package check

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/files"
)

// WHY: the rules on modules (typed ids, bounded lists, a pure domain) and
// the spec's reach key on internal/<m>/internal/, so code under cmd/
// escapes them all. cmd/ holds programs only, and a program declares no
// more functions than its wiring needs: the template's declares four, and
// six leave room for a few modules.
const maxWiringFunctions = 6

// WHY: go-arch-lint sees which component a file is in, never its package
// or what it declares: these findings come from the files themselves.
func wiringFindings(dir string) ([]string, error) {
	fset := token.NewFileSet()
	pkgs, err := commandPackages(fset, dir)
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, pkg := range slices.Sorted(maps.Keys(pkgs)) {
		if line, ok := wiringFinding(fset, pkg, pkgs[pkg]); ok {
			lines = append(lines, line)
		}
	}
	return lines, nil
}

func wiringFinding(fset *token.FileSet, pkg string, syntax []*ast.File) (string, bool) {
	for _, f := range syntax {
		if f.Name.Name != "main" {
			return fmt.Sprintf("%s: cmd-package: E7: package %s in %s is not main: cmd/ holds programs only, and code there "+
				"escapes the rules on modules and the spec; move it into a module, or internal/platform/", place(fset, f.Package), f.Name.Name, pkg), true
		}
	}
	funcs := programFunctions(syntax)
	if len(funcs) <= maxWiringFunctions {
		return "", false
	}
	return fmt.Sprintf("%s: cmd-functions: E7: package main in %s declares %d functions, more than %d: a program only wires "+
		"the modules and the platform together, and code there escapes the rules on modules and the spec; move what isn't "+
		"wiring into a module, or internal/platform/", place(fset, funcs[maxWiringFunctions].Pos()), pkg, len(funcs), maxWiringFunctions), true
}

// WHY: a function written once per target system, in x_linux.go and
// x_windows.go, is one function of the program.
func programFunctions(syntax []*ast.File) []*ast.FuncDecl {
	var decls []ast.Decl
	for _, f := range syntax {
		decls = append(decls, f.Decls...)
	}
	seen := map[string]bool{}
	var funcs []*ast.FuncDecl
	for _, d := range decls {
		fn, ok := d.(*ast.FuncDecl)
		if ok && !seen[funcKey(fn)] {
			seen[funcKey(fn)] = true
			funcs = append(funcs, fn)
		}
	}
	return funcs
}

func funcKey(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	return types.ExprString(fn.Recv.List[0].Type) + "." + fn.Name.Name
}

func place(fset *token.FileSet, pos token.Pos) string {
	p := fset.Position(pos)
	return fmt.Sprintf("%s:%d", p.Filename, p.Line)
}

// WHY: Go builds no test into a program, and no testdata, _ or .
// directory: neither does this read them.
func commandPackages(fset *token.FileSet, dir string) (map[string][]*ast.File, error) {
	pkgs := map[string][]*ast.File{}
	root := filepath.Join(dir, "cmd")
	if _, err := os.Stat(root); errors.Is(err, fs.ErrNotExist) {
		return pkgs, nil
	}
	err := filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir():
			return skipIgnored(file != root, d.Name())
		case filepath.Ext(file) != ".go" || strings.HasSuffix(file, "_test.go"):
			return nil
		}
		name, f, err := parseFile(fset, dir, file)
		if err == nil {
			pkgs[path.Dir(name)] = append(pkgs[path.Dir(name)], f)
		}
		return err
	})
	return pkgs, err
}

func skipIgnored(below bool, name string) error {
	if below && (name == "testdata" || strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".")) {
		return filepath.SkipDir
	}
	return nil
}

// WHY: the file is parsed under its slash-separated name from the module's
// root, which the findings then carry.
func parseFile(fset *token.FileSet, dir, file string) (string, *ast.File, error) {
	name, _ := files.Rel(dir, file)
	src, err := files.ReadIn(dir, name)
	if err != nil {
		return "", nil, err
	}
	f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
	return name, f, err
}
