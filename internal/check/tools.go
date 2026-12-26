package check

import (
	"context"
	"errors"
	"fmt"
	"go/build"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/platform/parallel"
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

func (r ran) result(findingCode int, text []byte) Result {
	switch {
	case r.err != nil:
		return failed(r.err)
	case r.out.Code == 0:
		return Result{}
	case r.out.Code == findingCode:
		return found(nonEmpty(text))
	}
	return failed(fmt.Errorf("exit %d: %s", r.out.Code, strings.TrimSpace(string(r.out.Stderr))))
}

// WHY: deadcode follows the calls from main on one system. A function only
// Windows code calls is dead on Linux, and one in a Windows file is never
// built there: a function is dead when every system that builds it says so.
func deadcodeGate(ctx context.Context, o Options) Result {
	if fi, err := os.Stat(filepath.Join(o.Dir, "cmd")); err != nil || !fi.IsDir() {
		return Result{}
	}
	dead, err := eachSystem(func(goos string) Result {
		out, err := run.Run(ctx, run.Cmd{Dir: o.Dir, Env: []string{"GOOS=" + goos}, Argv: []string{"deadcode", "./cmd/..."}})
		if err == nil && out.Code != 0 {
			err = fmt.Errorf("exit %d: %s", out.Code, strings.TrimSpace(string(out.Stderr)))
		}
		return Result{Findings: nonEmpty(out.Stdout), Err: err}
	})
	if err != nil {
		return failed(err)
	}
	var lines []string
	for _, l := range slices.Concat(slices.Collect(maps.Values(dead))...) {
		if !aliveSomewhere(o.Dir, l, dead) {
			lines = append(lines, l)
		}
	}
	return found(lines)
}

// WHY: a system that builds the function's file and doesn't report it
// calls it.
func aliveSomewhere(dir, line string, dead map[string][]string) bool {
	file, _, _ := strings.Cut(line, ":")
	for goos, lines := range dead {
		if !slices.Contains(lines, line) && builds(dir, file, goos) {
			return true
		}
	}
	return false
}

// WHY: go/build applies a file's name and its //go:build line as the go
// tool does. A file it can't read counts as unbuilt, so its finding stays.
func builds(dir, file, goos string) bool {
	ctxt := build.Default
	ctxt.GOOS = goos
	if !filepath.IsAbs(file) {
		file = filepath.Join(dir, file)
	}
	ok, err := ctxt.MatchFile(filepath.Dir(file), filepath.Base(file))
	return err == nil && ok
}

// WHY: a nil a Windows file lets through panics on Windows, so each
// system's findings count.
func nilawayGate(ctx context.Context, o Options) Result {
	lines, err := eachSystem(func(goos string) Result {
		out, err := run.Run(ctx, run.Cmd{Dir: o.Dir, Env: []string{"GOOS=" + goos}, Argv: []string{"nilaway", "-pretty-print=false", "./..."}})
		r := ran{out, err}.result(3, out.Stderr)
		r.Findings = fromModule(o.Dir, r.Findings)
		return r
	})
	if err != nil {
		return failed(err)
	}
	return found(slices.Concat(slices.Collect(maps.Values(lines))...))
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

// WHY: each system's run reads the module apart from the others, so they
// run at once. eachSystem returns each one's findings by system, or the
// first error.
func eachSystem(f func(goos string) Result) (map[string][]string, error) {
	systems := guard.Systems()
	rs := parallel.Map(systems, len(systems), f)
	out := map[string][]string{}
	for i, r := range rs {
		if r.Err != nil {
			return nil, fmt.Errorf("%s: %w", systems[i], r.Err)
		}
		out[systems[i]] = r.Findings
	}
	return out, nil
}

func vulnGate(ctx context.Context, o Options) Result {
	argv := []string{"govulncheck", "./..."}
	if o.VulnDB != "" {
		argv = []string{"govulncheck", "-db", o.VulnDB, "./..."}
	}
	out, err := run.Command(ctx, o.Dir, argv...)
	r := ran{out, err}.result(3, out.Stdout)
	r.Findings = keep(r.Findings, "Vulnerability #")
	return r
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
