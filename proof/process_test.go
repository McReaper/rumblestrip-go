package proof_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// WHY: run gives every process Rumblestrip starts a deadline, so a hung
// tool can't hang the hook or the gate that started it. A process started
// anywhere else would have none. Elsewhere, os/exec may only look a tool
// up, which starts nothing.
func TestOnlyRunStartsAProcess(t *testing.T) {
	parallel(t)
	var found []string
	for _, root := range []string{"../cmd", "../internal"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				found = append(found, startsAProcess(t, path)...)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(found) > 0 {
		t.Errorf("only internal/platform/run starts a process:\n%s", strings.Join(found, "\n"))
	}
}

func startsAProcess(t *testing.T, path string) []string {
	t.Helper()
	slash := filepath.ToSlash(path)
	if !strings.HasSuffix(slash, ".go") || strings.HasSuffix(slash, "_test.go") || strings.Contains(slash, "/testdata/") || strings.HasPrefix(slash, "../internal/platform/run/") {
		return nil
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	names := processImports(t, f)
	var found []string
	if names["."] != "" {
		found = append(found, slash+": a dot import of "+names["."])
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if door := processDoor(n, names); door != "" {
			found = append(found, fset.Position(n.Pos()).String()+": "+door)
		}
		return true
	})
	return found
}

// WHY: an import may rename os or os/exec; the name it gives is what the
// file's code calls.
func processImports(t *testing.T, f *ast.File) map[string]string {
	t.Helper()
	names := map[string]string{}
	for _, imp := range f.Imports {
		pkg, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			t.Fatal(err)
		}
		name := pkg[strings.LastIndex(pkg, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if pkg == "os" || pkg == "os/exec" {
			names[name] = pkg
		}
	}
	return names
}

// WHY: exec.Command, exec.CommandContext and exec.Cmd each start a process
// or build one; os.StartProcess starts one.
func processDoor(n ast.Node, names map[string]string) string {
	sel, ok := n.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	x, ok := sel.X.(*ast.Ident)
	if !ok {
		return ""
	}
	switch names[x.Name] {
	case "os/exec":
		if sel.Sel.Name != "LookPath" {
			return "exec." + sel.Sel.Name
		}
	case "os":
		if sel.Sel.Name == "StartProcess" {
			return "os.StartProcess"
		}
	}
	return ""
}
