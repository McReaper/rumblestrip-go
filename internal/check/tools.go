package check

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/finding"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
	"github.com/McReaper/rumblestrip-go/internal/spec"
)

// WHY: each tool says "found something" with its own exit code (1 for
// golangci-lint, 3 for nilaway and govulncheck); any other code means it
// could not run, which fails the gate rather than passing it silently.
type ran struct {
	out run.Output
	err error
}

func (r ran) result(findingCode int, lines []string) Result {
	switch {
	case r.err != nil:
		return failed(r.err)
	case r.out.Code == 0:
		return Result{}
	case r.out.Code == findingCode:
		return Result{Findings: unique(toolFindings(lines))}
	}
	return failed(fmt.Errorf("exit %d: %s", r.out.Code, strings.TrimSpace(string(r.out.Stderr))))
}

var (
	toolAt    = regexp.MustCompile(`^([^\s:]+):(\d+):(?:(\d+):)? (.*)$`)
	toolLabel = regexp.MustCompile(`^([a-z][a-z0-9-]*): (.*)$`)
)

// WHY: a tool writes each finding as a line: where, "file:line:" and the
// column some add, then what, which some lead with a label of their own, a
// rule or a level. The line is read once, where the tool ran.
func toolFindings(lines []string) []finding.Finding {
	out := make([]finding.Finding, 0, len(lines))
	for _, l := range lines {
		f := located(l)
		if m := toolLabel.FindStringSubmatch(f.Subject); m != nil {
			f.Rule, f.Subject = m[1], m[2]
		}
		out = append(out, f)
	}
	return out
}

// WHY: a line whose place doesn't read, a number past what an int holds,
// is kept whole at no line, as a line that names no place is.
func located(l string) finding.Finding {
	unread := finding.Finding{Line: finding.NoLine, Subject: l}
	m := toolAt.FindStringSubmatch(l)
	if m == nil {
		return unread
	}
	line, lineOK := number(m[2])
	column, columnOK := number(m[3])
	if !lineOK || !columnOK {
		return unread
	}
	return finding.Finding{File: m[1], Line: line, Column: column, Subject: m[4]}
}

// WHY: a tool that names no column leaves it empty, which reads as 0.
func number(s string) (int, bool) {
	if s == "" {
		return 0, true
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

func deadcodeGate(ctx context.Context, o Options) Result {
	if fi, err := os.Stat(filepath.Join(o.Dir, "cmd")); err != nil || !fi.IsDir() {
		return Result{}
	}
	out, err := run.Run(ctx, run.Cmd{Dir: o.Dir, Argv: []string{"deadcode", "./cmd/..."}})
	if err == nil && out.Code != 0 {
		err = fmt.Errorf("exit %d: %s", out.Code, strings.TrimSpace(string(out.Stderr)))
	}
	if err != nil {
		return failed(err)
	}
	return Result{Findings: unique(toolFindings(nonEmpty(out.Stdout)))}
}

func nilawayGate(ctx context.Context, o Options) Result {
	out, err := run.Run(ctx, run.Cmd{Dir: o.Dir, Argv: []string{"nilaway", "-pretty-print=false", "./..."}})
	return ran{out, err}.result(3, fromModule(o.Dir, nonEmpty(out.Stderr)))
}

var goFileAt = regexp.MustCompile(`^(.+?\.go):\d+`)

// WHY: nilaway names each file by its absolute path. The owner's summary
// and the annotations name it from the module's root, as every gate does,
// or GitHub pins the annotation to no line.
func fromModule(dir string, lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if m := goFileAt.FindStringSubmatchIndex(l); m != nil {
			l = rel(dir, l[:m[3]]) + l[m[3]:]
		}
		out = append(out, l)
	}
	return out
}

func vulnGate(ctx context.Context, o Options) Result {
	argv := []string{"govulncheck", "./..."}
	if o.VulnDB != "" {
		argv = []string{"govulncheck", "-db", o.VulnDB, "./..."}
	}
	out, err := run.Command(ctx, o.Dir, argv...)
	return ran{out, err}.result(3, keep(nonEmpty(out.Stdout), "Vulnerability #"))
}

// WHY: the program people run is judged beside its tests, by Rumblestrip
// itself (see smokeFindings).
func testGate(ctx context.Context, o Options) Result {
	r := goTests(ctx, o)
	smoked, err := smokeFindings(ctx, o.Dir)
	r.Findings = append(r.Findings, smoked...)
	r.Err = errors.Join(r.Err, err)
	return r
}

func goTests(ctx context.Context, o Options) Result {
	pkgs, err := testedPackages(ctx, o.Dir)
	if err != nil {
		return failed(err)
	}
	if len(pkgs) == 0 {
		return Result{}
	}
	argv := []string{"go", "test", "-json", "-count=1"}
	if o.Race {
		argv = append(argv, "-race")
	}
	out, err := run.Command(ctx, o.Dir, append(argv, pkgs...)...)
	switch {
	case err != nil:
		return failed(err)
	case out.Code == 0:
		return Result{}
	case out.Code != 1:
		return failed(fmt.Errorf("exit %d: %s", out.Code, strings.TrimSpace(string(out.Stderr))))
	}
	if fs := testFindings(o.Dir, out.Stdout); len(fs) > 0 {
		return Result{Findings: fs}
	}
	return failed(fmt.Errorf("go test failed and named no test: %s", strings.TrimSpace(string(out.Stderr))))
}

// WHY: the spec's own test runs every scenario together; the spec gate
// runs each one alone, and says why one fails. Run here too, a scenario
// that fails would be reported twice, once as a test of the spec's package.
func testedPackages(ctx context.Context, dir string) ([]string, error) {
	out, err := run.Command(ctx, dir, "go", "list", "-f", "{{.ImportPath}} {{.Dir}}", "./...")
	if err != nil {
		return nil, err
	}
	if out.Code != 0 {
		return nil, fmt.Errorf("go list: %s", strings.TrimSpace(string(out.Stderr)))
	}
	specDir := filepath.Join(dir, spec.Dir)
	var pkgs []string
	for l := range strings.Lines(string(out.Stdout)) {
		path, pkgDir, ok := strings.Cut(strings.TrimSpace(l), " ")
		if !ok || pkgDir == specDir || strings.HasPrefix(pkgDir, specDir+string(filepath.Separator)) {
			continue
		}
		pkgs = append(pkgs, path)
	}
	return pkgs, nil
}

func keep(lines []string, prefixes ...string) []string {
	var out []string
	for _, l := range lines {
		if slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(l, p) }) {
			out = append(out, l)
		}
	}
	return out
}
