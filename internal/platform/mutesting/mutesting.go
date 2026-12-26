// Package mutesting runs go-mutesting and reads the report it writes.
package mutesting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/McReaper/rumblestrip-go/internal/platform/gotest"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// Mutant is one mutation: where it starts, the mutator, the first line it
// wrote (empty when it only removed code), and whether a test killed it.
type Mutant struct {
	File    string
	Line    int
	Mutator string
	Wrote   string
	Killed  bool
	// DropsErrorReturn: the mutant only removes the return that passes
	// the error on in an `if err != nil` block (ErrCheck), or the return of
	// the nil check right after it on a value the same call returned.
	DropsErrorReturn bool
}

// Run mutates the packages in dir, given as ./dir patterns, and returns the
// mutants. go-mutesting writes each mutant over the source while the tests
// run: dir must be a copy. The packages' tests run once first, and must
// pass.
//
// WHY: go-mutesting exits 0 whether mutants lived or not. It exits 3 when
// it could not run, and 1 or 2 when it stopped on a fatal error or a panic.
// Any of those must fail the gate, not pass as a perfect score.
func Run(ctx context.Context, dir string, pkgs []string) ([]Mutant, error) {
	timeout, err := firstRun(ctx, dir, pkgs)
	if err != nil {
		return nil, err
	}
	argv := append([]string{"go-mutesting", fmt.Sprintf("--exec-timeout=%d", timeout)}, pkgs...)
	out, err := run.Command(ctx, dir, argv...)
	if err != nil {
		return nil, err
	}
	if out.Code != 0 {
		return nil, fmt.Errorf("go-mutesting: exit %d: %s", out.Code, strings.TrimSpace(string(out.Stderr)))
	}
	return Read(dir)
}

// Buildable splits pkgs, ./dir patterns of the module in dir, into those
// with a Go file that builds on this system and those without one, a
// package only for Windows on Linux say.
//
// WHY: go test fails on a package whose every Go file a build constraint
// excludes, and go-mutesting finds nothing in it to mutate.
func Buildable(ctx context.Context, dir string, pkgs []string) (builds, excluded []string, err error) {
	for _, p := range pkgs {
		out, err := run.Command(ctx, dir, "go", "list", "-e", "-f", "{{if or .GoFiles .CgoFiles}}builds{{end}}", p)
		if err != nil {
			return nil, nil, err
		}
		if out.Code != 0 {
			return nil, nil, fmt.Errorf("go list %s: %s", p, strings.TrimSpace(string(out.Stderr)))
		}
		if strings.TrimSpace(string(out.Stdout)) == "builds" {
			builds = append(builds, p)
		} else {
			excluded = append(excluded, p)
		}
	}
	return builds, excluded, nil
}

// WHY: go-mutesting counts a mutant killed whenever go test fails. Tests
// that fail before any mutant would kill them all, and the hollow tests the
// gate exists to catch would pass. They can pass in the tree and fail on
// the copy, which holds only the files git sees.
//
// It returns the timeout of each mutant's tests, in seconds. go-mutesting
// stops them after 10 s unless told otherwise, and counts a stopped test as
// a kill. A package whose tests run longer would kill every mutant. So the
// timeout adds twice the slowest package's first run to those 10 s, for a
// busy machine.
func firstRun(ctx context.Context, dir string, pkgs []string) (timeout int, err error) {
	out, err := run.Command(ctx, dir, append([]string{"go", "test", "-json", "-count=1"}, pkgs...)...)
	if err != nil {
		return 0, err
	}
	events := gotest.Events(out.Stdout)
	if out.Code != 0 {
		return 0, fmt.Errorf("the tests fail on the copy before any mutant, and go-mutesting would count every mutant killed. "+
			"The copy holds only the files git sees, without .git, so a test that needs another file fails there:\n%s",
			strings.TrimSpace(failures(events)+string(out.Stderr)))
	}
	return int(math.Ceil((10*time.Second + 2*gotest.Slowest(events)).Seconds())), nil
}

// WHY: the output of the tests that failed, and the compiler's, say why.
func failures(events []gotest.Event) string {
	failed := map[string]bool{}
	for _, e := range events {
		if e.Action == "fail" {
			failed[e.Package+" "+e.Test] = true
		}
	}
	var b strings.Builder
	for _, e := range events {
		if e.Action == "build-output" || e.Action == "output" && failed[e.Package+" "+e.Test] {
			b.WriteString(e.Output)
		}
	}
	return b.String()
}

type entry struct {
	Mutator struct {
		Name string `json:"mutatorName"`
		File string `json:"originalFilePath"`
		Line int    `json:"originalStartLine"`
	} `json:"mutator"`
	Diff string `json:"diff"`
}

type report struct {
	Escaped  []entry `json:"escaped"`
	Killed   []entry `json:"killed"`
	TimedOut []entry `json:"timeouted"`
}

// Read reads the report.json go-mutesting wrote in dir: a timed out mutant
// counts as killed.
func Read(dir string) (ms []Mutant, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", dir, err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	data, err := root.ReadFile("report.json")
	if err != nil {
		return nil, fmt.Errorf("read go-mutesting's report: %w", err)
	}
	var r report
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("decode go-mutesting's report: %w", err)
	}
	src := sources{root: root, files: map[string]map[int]bool{}}
	for _, e := range r.Escaped {
		ms = append(ms, e.mutant(false, src))
	}
	for _, e := range slices.Concat(r.Killed, r.TimedOut) {
		ms = append(ms, e.mutant(true, src))
	}
	return ms, nil
}

func (e entry) mutant(killed bool, src sources) Mutant {
	m := e.Mutator
	return Mutant{
		File: filepath.ToSlash(m.File), Line: m.Line, Mutator: m.Name, Wrote: wrote(e.Diff), Killed: killed,
		DropsErrorReturn: m.Name == "branch/if" && src.droppable(m.File)[m.Line],
	}
}

// WHY: go-mutesting's diff shows a few lines around the change, not the
// whole statement it removed nor the error's check above a nil check. The
// source holds both. go-mutesting restores it after each mutant.
type sources struct {
	root  *os.Root
	files map[string]map[int]bool
}

// WHY: a file that can't be read or parsed leaves no return out.
func (s sources) droppable(file string) map[int]bool {
	if lines, ok := s.files[file]; ok {
		return lines
	}
	s.files[file] = map[int]bool{}
	data, err := s.root.ReadFile(filepath.FromSlash(file))
	if err != nil {
		return s.files[file]
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, data, parser.SkipObjectResolution)
	if err != nil {
		return s.files[file]
	}
	s.files[file] = droppableReturns(fset, f)
	return s.files[file]
}

func wrote(diff string) string {
	for l := range strings.Lines(diff) {
		if strings.HasPrefix(l, "+") && !strings.HasPrefix(l, "+++") {
			return strings.TrimSpace(l[1:])
		}
	}
	return ""
}
