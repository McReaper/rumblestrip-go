package staledocs

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
)

// Agents tells an agent where code goes, from the module's root.
const Agents = "AGENTS.md"

var backticked = regexp.MustCompile("`([^`]+)`")

// Names returns what the agent's maps of the module at dir name that its
// code doesn't hold: a path AGENTS.md names that doesn't exist (E1), and a
// type of a module's domain its glossary doesn't define (E4).
//
// WHY: an agent follows both to the letter, and a test of the app's that
// checked them is one it may change or delete: Rumblestrip checks them
// itself.
func Names(dir string) (out []Finding, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("read the module: %w", err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	if out, err = agentsPaths(root); err != nil {
		return nil, err
	}
	domains, err := fs.Glob(root.FS(), "internal/*/internal/domain/*.go")
	if err != nil {
		return nil, fmt.Errorf("find the domains: %w", err)
	}
	for _, file := range domains {
		more, err := glossary(root, file)
		if err != nil {
			return nil, err
		}
		out = append(out, more...)
	}
	return out, nil
}

func agentsPaths(root *os.Root) ([]Finding, error) {
	doc, err := root.ReadFile(Agents)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", Agents, err)
	}
	var out []Finding
	for i, line := range strings.Split(string(doc), "\n") {
		for _, p := range missing(root, line) {
			out = append(out, Finding{
				Rule: "agents-path", Criterion: "E1", File: Agents, Line: i + 1, Subject: Agents + " names " + p + ", which doesn't exist",
				Fix: "an agent follows it to the letter, and a path that's gone sends it looking, or making one in the wrong place; put the code back, or ask the owner to change " + Agents,
			})
		}
	}
	return out, nil
}

func missing(root *os.Root, line string) []string {
	var out []string
	for _, m := range backticked.FindAllStringSubmatch(line, -1) {
		p, ok := asPath(root, m[1])
		if _, err := root.Stat(p); ok && err != nil {
			out = append(out, m[1])
		}
	}
	return out
}

// WHY: a path in backticks is relative, its first segment at the module's
// root, and holds no space, placeholder or wildcard: a package's path, a
// URL, a branch, a MIME type, a home or absolute path, ./... or a flag is
// none. A file's :line is no part of its path.
func asPath(root *os.Root, text string) (string, bool) {
	if !strings.Contains(text, "/") || strings.ContainsAny(text, " <*") || strings.Contains(text, "://") || strings.ContainsAny(text[:1], ".~/-") {
		return "", false
	}
	p, _, _ := strings.Cut(text, ":")
	p = strings.TrimSuffix(p, "/")
	first, _, _ := strings.Cut(p, "/")
	_, err := root.Stat(first)
	return p, err == nil
}

// WHY: the glossary is the module's words for people and agents: a type of
// its domain it doesn't define is a word each reader guesses at.
func glossary(root *os.Root, file string) ([]Finding, error) {
	if strings.HasSuffix(file, "_test.go") {
		return nil, nil
	}
	src, err := root.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", file, err)
	}
	fset := token.NewFileSet()
	// WHY: a file that doesn't parse is the compiler's to report: what
	// parses of it is read.
	f, err := parser.ParseFile(fset, file, src, parser.SkipObjectResolution)
	if f == nil {
		return nil, fmt.Errorf("parse %s: %w", file, err)
	}
	words := path.Join(path.Dir(path.Dir(path.Dir(file))), "GLOSSARY.md")
	defined, err := root.ReadFile(words)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("read %s: %w", words, err)
	}
	var out []Finding
	for _, t := range exportedTypes(f) {
		if !strings.Contains(string(defined), "- **"+t.Name+"**: ") {
			out = append(out, Finding{
				Rule: "glossary", Criterion: "E4", File: file, Line: fset.Position(t.Pos()).Line, Subject: words + " doesn't define " + t.Name,
				Fix: "the glossary is the module's words for people and agents, and a type it leaves out is a word each reader guesses at; " +
					"add a line \"- **" + t.Name + "**: what it means here\"",
			})
		}
	}
	return out, nil
}

func exportedTypes(f *ast.File) []*ast.Ident {
	var out []*ast.Ident
	for _, decl := range f.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if ok && gen.Tok == token.TYPE {
			out = append(out, exported(gen.Specs)...)
		}
	}
	return out
}

func exported(specs []ast.Spec) []*ast.Ident {
	var out []*ast.Ident
	for _, spec := range specs {
		if ts, ok := spec.(*ast.TypeSpec); ok && ts.Name.IsExported() {
			out = append(out, ts.Name)
		}
	}
	return out
}
