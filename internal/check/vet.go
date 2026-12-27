package check

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/analyzers/all"
	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/platform/files"
	"github.com/McReaper/rumblestrip-go/internal/platform/finding"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
	"golang.org/x/tools/go/analysis/checker"
	"golang.org/x/tools/go/packages"
)

// WHY: the analyzers find nothing in code they never read, which is no
// pass: a package that doesn't load, an analysis that couldn't run, and a
// load that found no package where the module holds Go all fail the gate.
func vetFor(goos, pattern string) func(context.Context, Options) Result {
	return func(_ context.Context, o Options) Result {
		cfg := &packages.Config{Mode: packages.LoadAllSyntax, Dir: o.Dir, Tests: true, Env: append(os.Environ(), run.NoWorkspace, "GOOS="+goos)}
		pkgs, err := packages.Load(cfg, pattern)
		if err != nil {
			return failed(fmt.Errorf("load packages: %w", err))
		}
		if len(pkgs) == 0 {
			return noPackage(o.Dir, goos, pattern)
		}
		pkgs = judged(o.Dir, pkgs)
		graph, err := checker.Analyze(all.Analyzers(), pkgs, nil)
		if err != nil {
			return failed(fmt.Errorf("analyze: %w", err))
		}
		fs := loadErrors(o.Dir, pkgs)
		for act := range graph.All() {
			fs = append(fs, diagnostics(o.Dir, act)...)
		}
		return Result{Findings: unique(fs)}
	}
}

// WHY: the gate judges the module's code as Go builds it for one system. A
// directory named alone whose every file that system leaves out is the
// other system's to judge, and Go's generated test main holds no code of
// the module.
func judged(dir string, pkgs []*packages.Package) []*packages.Package {
	return slices.DeleteFunc(pkgs, func(p *packages.Package) bool {
		excluded := len(p.GoFiles) == 0 && len(p.CompiledGoFiles) == 0 && len(p.IgnoredFiles) > 0
		_, inModule := moduleFile(dir, p)
		testMain := !inModule && strings.HasSuffix(p.ID, ".test")
		return excluded || testMain
	})
}

var criterionFirst = regexp.MustCompile(`(?s)^([A-Z]\d*(?:/[A-Z]\d*)*): (.*)$`)

// WHY: an analyzer writes its message, and a secret rule its description,
// as one sentence, the criterion first: one (T2), or several (M3/M7).
func criterionOf(f finding.Finding) finding.Finding {
	if m := criterionFirst.FindStringSubmatch(f.Subject); m != nil {
		f.Criterion, f.Subject = m[1], m[2]
	}
	return f
}

func diagnostics(dir string, act *checker.Action) []finding.Finding {
	if !act.IsRoot {
		return nil
	}
	if act.Err != nil {
		return []finding.Finding{actionError(dir, act)}
	}
	var fs []finding.Finding
	for _, d := range act.Diagnostics {
		p := act.Package.Fset.Position(d.Pos)
		fs = append(fs, criterionOf(finding.Finding{Rule: act.Analyzer.Name, File: rel(dir, p.Filename), Line: p.Line, Subject: d.Message}))
	}
	return fs
}

// WHY: every analyzer skips a package that doesn't compile alike, so that
// error is the package's, said once; on one that compiles, the error is
// the analyzer's own.
func actionError(dir string, act *checker.Action) finding.Finding {
	why := act.Err.Error()
	if !act.Package.IllTyped {
		why = act.Analyzer.Name + ": " + why
	}
	return inPackage(dir, act.Package, finding.Finding{Rule: "analysis", Subject: act.Package.PkgPath + ": " + oneLine(why)})
}

// WHY: a package-wide finding sits on the first line of the package's first
// file in the module.
func inPackage(dir string, pkg *packages.Package, f finding.Finding) finding.Finding {
	f.Line = finding.NoLine
	if file, ok := moduleFile(dir, pkg); ok {
		f.File, f.Line = rel(dir, file), 1
	}
	return f
}

func moduleFile(dir string, pkg *packages.Package) (string, bool) {
	for _, f := range pkg.GoFiles {
		if _, inside := files.Rel(dir, f); inside {
			return f, true
		}
	}
	return "", false
}

// WHY: Go lists each package's own errors, and a dependency's errors
// leave its importers ill-typed: every package reached is read.
func loadErrors(dir string, pkgs []*packages.Package) []finding.Finding {
	var fs []finding.Finding
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		for _, e := range p.Errors {
			fs = append(fs, loadError(dir, p, e))
		}
	})
	return fs
}

func loadError(dir string, p *packages.Package, e packages.Error) finding.Finding {
	f := finding.Finding{Rule: "load", Line: finding.NoLine, Subject: p.PkgPath + " does not load: " + oneLine(e.Msg)}
	if where, ok := inModule(dir, e.Pos); ok {
		f.File, f.Line = rel(dir, where.file), where.line
		return f
	}
	if e.Pos != "" && e.Pos != "-" {
		f.Subject += " (" + rel(dir, e.Pos) + ")"
	}
	return f
}

// WHY: go list's advice spans lines, and a finding is one.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

var errorAt = regexp.MustCompile(`^(.+?):(\d+)(?::\d+)?$`)

// WHY: go list names a file from the directory it ran in, the type checker
// by its full path; a place outside the module is no line of the change.
func inModule(dir, pos string) (at, bool) {
	m := errorAt.FindStringSubmatch(pos)
	if m == nil {
		return at{}, false
	}
	line, err := strconv.Atoi(m[2])
	file := m[1]
	if !filepath.IsAbs(file) {
		file = filepath.Join(dir, file)
	}
	_, inside := files.Rel(dir, file)
	return at{file, line}, err == nil && inside
}

// WHY: Go builds none of a module's files for a system their build
// constraints exclude, nor any once it reads another module: the gate
// then fails on the first Go file it left out that some target builds.
func noPackage(dir, goos, pattern string) Result {
	file, err := firstGoFile(dir)
	if err != nil {
		return failed(fmt.Errorf("look for Go files: %w", err))
	}
	if file == "" {
		return Result{}
	}
	return Result{Findings: []finding.Finding{{
		Rule: "load", File: rel(dir, file), Line: 1, Subject: pattern + " loaded no package for " + goos + ", though the module holds Go files",
	}}}
}

func firstGoFile(dir string) (string, error) {
	var first string
	err := filepath.WalkDir(dir, func(file string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir():
			return skipOtherCode(dir, file, d.Name())
		case aTargetBuilds(dir, file):
			first = file
			return fs.SkipAll
		}
		return nil
	})
	return first, err
}

// WHY: a Go file counts if Go builds it for a system an app targets: not
// one behind //go:build ignore, a tools tag or another system's name.
func aTargetBuilds(dir, file string) bool {
	return filepath.Ext(file) == ".go" && slices.ContainsFunc(guard.Systems(), func(goos string) bool { return builds(dir, file, goos) })
}

// WHY: ./... leaves out what Go never builds, vendor/ and every other
// module, a directory with a go.mod of its own.
func skipOtherCode(root, dir, name string) error {
	if dir == root {
		return nil
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil || ignored(name) || name == "vendor" {
		return filepath.SkipDir
	}
	return nil
}
