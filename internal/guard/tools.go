package guard

import (
	"context"
	"fmt"
	"go/ast"
	"go/constant"
	"go/types"
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/McReaper/rumblestrip-go/internal/platform/files"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// Tool is an operation the app serves as an MCP tool, as its op.Op literal
// declares it: the package that declares it, its effect, its arguments by
// their JSON names, and its result.
type Tool struct {
	Dir    string
	Effect string
	Args   map[string]Arg
	Result string
}

// Arg is one argument of a tool: the JSON it takes, and whether a call
// must give it.
type Arg struct {
	Type     string
	Required bool
}

// WHY: an agent calls an MCP tool by its name and arguments, and trusts its
// result and effect: changing one breaks agents, like an API break (E5).
// Both sides are read from the code, never run, so no program the change
// builds says what the owner approves. A head that doesn't type-check
// fails the lint and the tests, which hold the change until it builds. A
// base that doesn't leaves nothing to compare: the owner decides.
func toolChanges(ctx context.Context, r *reading) ([]Finding, error) {
	if !touchesTools(r.d) {
		return nil, nil
	}
	after, builds := readable(r.Dir)
	if !builds {
		return nil, nil
	}
	old, err := r.baseTree(ctx)
	if err != nil {
		return nil, err
	}
	before, built := readable(old)
	if !built {
		return []Finding{{Rule: "protected-tools", Criterion: "E5", Subject: "the MCP tools can't be compared: the base doesn't type-check", Fix: "so the owner approves the change before merge"}}, nil
	}
	return ToolChanges(before, after), nil
}

func readable(dir string) (map[string]Tool, bool) {
	t, err := Tools(dir)
	return t, err == nil
}

// WHY: a tool comes from the code, its libraries or a file they embed.
func touchesTools(d Diff) bool {
	return slices.ContainsFunc(d.Files, func(f File) bool {
		return !isTestFile(f.Path) && path.Ext(f.Path) != ".md" && !strings.HasPrefix(f.Path, specDir)
	})
}

// Tools returns the MCP tools the module at dir declares, by name: each
// op.Op literal of its own code. A module that doesn't type-check can't be
// read.
func Tools(dir string) (map[string]Tool, error) {
	if !hasGoMod(dir) {
		return map[string]Tool{}, nil
	}
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedModule,
		Dir:  dir,
		Env:  append(os.Environ(), run.NoWorkspace),
	}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return nil, fmt.Errorf("load packages: %w", err)
	}
	out := map[string]Tool{}
	for _, p := range pkgs {
		if len(p.Errors) > 0 {
			return nil, p.Errors[0]
		}
		if p.Module != nil && p.Module.Main {
			declared(dir, p, out)
		}
	}
	return out, nil
}

// WHY: a directory with no go.mod declares no tool.
func hasGoMod(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "go.mod"))
	return err == nil
}

func declared(dir string, p *packages.Package, out map[string]Tool) {
	for _, f := range p.Syntax {
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			if name, t, isOp := operation(p, lit); isOp {
				t.Dir, _ = files.Rel(dir, path.Dir(p.Fset.Position(lit.Pos()).Filename))
				out[name] = t
			}
			return true
		})
	}
}

// WHY: an operation is a literal of the platform's generic Op, whose type
// arguments are its arguments and its result, and whose Name and Effect
// are constants.
func operation(p *packages.Package, lit *ast.CompositeLit) (string, Tool, bool) {
	named, ok := p.TypesInfo.TypeOf(lit).(*types.Named)
	if !ok || named.Obj().Name() != "Op" || named.Obj().Pkg() == nil || !strings.HasSuffix(named.Obj().Pkg().Path(), "/internal/platform/op") || named.TypeArgs().Len() != 2 {
		return "", Tool{}, false
	}
	t := Tool{Effect: "overwriting or deleting", Args: arguments(named.TypeArgs().At(0)), Result: describe(named.TypeArgs().At(1), 0)}
	var name string
	for _, e := range lit.Elts {
		kv, ok := e.(*ast.KeyValueExpr)
		key, isKey := kv.Key.(*ast.Ident)
		if !ok || !isKey {
			continue
		}
		v := p.TypesInfo.Types[kv.Value].Value
		switch {
		case key.Name == "Name" && v != nil && v.Kind() == constant.String:
			name = constant.StringVal(v)
		case key.Name == "Effect" && v != nil:
			t.Effect = effectOf(v.ExactString())
		}
	}
	return name, t, name != ""
}

// WHY: the platform's effects are ReadOnly, Additive and Destructive, from
// 1. By the protocol's defaults, a tool stating nothing may destroy.
func effectOf(value string) string {
	switch value {
	case "1":
		return "reading only"
	case "2":
		return "adding only"
	}
	return "overwriting or deleting"
}

// WHY: a field's JSON name, and omitempty or omitzero, make the tool's
// argument, and whether a call must give it, as the MCP library's schema
// has them.
func arguments(t types.Type) map[string]Arg {
	out := map[string]Arg{}
	s, ok := t.Underlying().(*types.Struct)
	for i := 0; ok && i < s.NumFields(); i++ {
		name, omit, keep := jsonField(s.Field(i), s.Tag(i))
		if keep {
			out[name] = Arg{Type: describe(s.Field(i).Type(), 0), Required: !omit}
		}
	}
	return out
}

func jsonField(f *types.Var, tag string) (name string, omitempty, keep bool) {
	name, opts, _ := strings.Cut(reflect.StructTag(tag).Get("json"), ",")
	if !f.Exported() || name == "-" {
		return "", false, false
	}
	return cmpOr(name, f.Name()), strings.Contains(opts, "omitempty") || strings.Contains(opts, "omitzero"), true
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// WHY: what an agent sends or reads is JSON: a struct by its fields' JSON
// names, a list or a map by what it holds, any other value by its kind.
func describe(t types.Type, depth int) string {
	switch u := t.Underlying().(type) {
	case *types.Struct:
		return fieldsOf(u, depth)
	case *types.Slice:
		return "[]" + describe(u.Elem(), depth)
	case *types.Pointer:
		return describe(u.Elem(), depth)
	case *types.Map:
		return "map[" + describe(u.Key(), depth) + "]" + describe(u.Elem(), depth)
	case *types.Basic:
		return u.Name()
	}
	return types.TypeString(t, nil)
}

func fieldsOf(s *types.Struct, depth int) string {
	if depth > 3 {
		return "{…}"
	}
	var fields []string
	for i := range s.NumFields() {
		if name, omit, keep := jsonField(s.Field(i), s.Tag(i)); keep {
			fields = append(fields, name+map[bool]string{true: "?"}[omit]+" "+describe(s.Field(i).Type(), depth+1))
		}
	}
	return "{" + strings.Join(fields, ", ") + "}"
}

// ToolChanges returns what a change does to the tools, by name, before and
// after it: each change the owner's.
func ToolChanges(before, after map[string]Tool) []Finding {
	var out []Finding
	for _, name := range keys(before, after) {
		b, wasTool := before[name]
		a, isTool := after[name]
		at := cmpOr(a.Dir, b.Dir)
		var phrases []string
		switch {
		case !wasTool:
			phrases = []string{"a new tool, " + CodeSpan(name)}
		case !isTool:
			phrases = []string{"the " + CodeSpan(name) + " tool is removed"}
		default:
			phrases = toolChange("the "+CodeSpan(name)+" tool", b, a)
		}
		for _, what := range phrases {
			out = append(out, Finding{
				Rule: "protected-tools", Criterion: "E5", File: at, Subject: what,
				Fix: "an agent calls a tool by its name and arguments and trusts its result and its effect, so the owner approves a change to them before merge",
			})
		}
	}
	return out
}

func keys[V any](a, b map[string]V) []string {
	out := slices.AppendSeq(slices.Collect(maps.Keys(a)), maps.Keys(b))
	slices.Sort(out)
	return slices.Compact(out)
}

func toolChange(tool string, b, a Tool) []string {
	out := argumentChanges(tool, b.Args, a.Args)
	if b.Result != a.Result {
		out = append(out, tool+"'s result changes")
	}
	if b.Effect != a.Effect {
		out = append(out, tool+"'s effect moves from "+b.Effect+" to "+a.Effect)
	}
	return out
}

func argumentChanges(tool string, b, a map[string]Arg) []string {
	var out []string
	for _, arg := range keys(b, a) {
		before, had := b[arg]
		after, has := a[arg]
		name := CodeSpan(arg)
		switch {
		case !had && after.Required:
			out = append(out, tool+" gains a required argument "+name)
		case !had:
			out = append(out, tool+" gains an argument "+name)
		case !has:
			out = append(out, tool+" loses its argument "+name)
		case before.Required != after.Required:
			out = append(out, tool+"'s argument "+name+" becomes "+map[bool]string{true: "required", false: "optional"}[after.Required])
		}
		if had && has && before.Type != after.Type {
			out = append(out, tool+"'s argument "+name+" changes what it accepts")
		}
	}
	return out
}
