// Package check runs every gate of Rumblestrip on a module, the same way on an
// agent's machine and in CI: lint, Rumblestrip's analyzers, sweep, dead code
// and nil flows for each target system, the layout, the dependencies, the
// tests, the spec's proof, the guard, the docs to reread, and the
// workflows, scripts and secrets.
package check

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/platform/files"
	"github.com/McReaper/rumblestrip-go/internal/platform/finding"
	"github.com/McReaper/rumblestrip-go/internal/platform/parallel"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
	"github.com/McReaper/rumblestrip-go/internal/pr"
	"golang.org/x/tools/go/packages"
)

// Options says what to check and how strictly.
type Options struct {
	Dir  string
	Base string
	Race bool
	// Title is the pull request's title, which only CI has: its gate runs
	// when it is set.
	Title string
	// PullRequest says Base is the pull request's own, as in CI: the rules
	// that judge a pull request run (see guard.PullRequestOnly).
	PullRequest bool
	// Only names the gates to run by their ID; empty runs every one.
	Only []string
	// VulnDB is the URL of the vulnerability database govulncheck reads,
	// the live one when empty. No flag sets it, so an app's gate always
	// reads the live one: only the proofs give it their snapshot.
	VulnDB string
	// WHY: the guard and the spec judge the same change, which a run
	// reads once (see runGates).
	diff func() (guard.Diff, error)
}

// Result is one gate's outcome: Gate is its name in the log, Title and
// Purpose what the owner reads.
type Result struct {
	ID       string
	Gate     string
	Title    string
	Purpose  string
	Findings []finding.Finding
	Notes    []finding.Finding
	Err      error
	// Off says why the owner turned the gate off: it didn't run.
	Off string
	// Remarks are what the run says, never failing: what the base's
	// OffFile names that this Rumblestrip can't read, and a pull request
	// over the size.
	Remarks []string
}

// Failed reports whether the gate fails the check: it found something, or
// it couldn't run. Notes, the changes for the owner to approve, never fail.
func (r Result) Failed() bool {
	return r.Err != nil || len(r.Findings) > 0
}

type gate struct {
	Gate
	run func(context.Context, Options) Result
}

// Gate is a gate as CI and the owner name it: ID for --only and the CI
// job that runs it alone, Name in the log, Title and Purpose for the owner.
type Gate struct {
	ID, Name, Title, Purpose string
}

// Run runs every gate in turn, or the ones o.Only names, and returns their
// results.
func Run(ctx context.Context, o Options) ([]Result, error) {
	gs := gates(o)
	if len(o.Only) > 0 {
		var err error
		if gs, err = only(gs, o.Only); err != nil {
			return nil, err
		}
	}
	return runGates(ctx, o, gs), nil
}

// Gates lists the gates Run runs for o, in order.
func Gates(o Options) []Gate {
	var out []Gate
	for _, g := range gates(o) {
		out = append(out, g.Gate)
	}
	return out
}

func only(gs []gate, ids []string) ([]gate, error) {
	var out []gate
	for _, id := range ids {
		i := slices.IndexFunc(gs, func(g gate) bool { return g.ID == id })
		if i < 0 {
			return nil, fmt.Errorf("rumblestrip check: no gate %q; the gates are %s (title needs --title)", id, strings.Join(gateIDs(gs), ", "))
		}
		out = append(out, gs[i])
	}
	return out, nil
}

func gateIDs(gs []gate) []string {
	ids := make([]string, 0, len(gs))
	for _, g := range gs {
		ids = append(ids, g.ID)
	}
	return ids
}

// Package runs the gates that judge one package on its own, the linters
// and Rumblestrip's analyzers per system: what an agent hears after each edit.
// pattern is a package path relative to o.Dir, like ./internal/notes.
func Package(ctx context.Context, o Options, pattern string) []Result {
	return runGates(ctx, o, perSystem(pattern))
}

// Compiles reports whether the packages pattern names in the module at dir
// compile for the host's system, their tests included.
func Compiles(ctx context.Context, dir, pattern string) bool {
	cfg := &packages.Config{Context: ctx, Mode: packages.NeedName | packages.NeedTypes, Dir: dir, Tests: true, Env: append(os.Environ(), run.NoWorkspace)}
	pkgs, err := packages.Load(cfg, pattern)
	if err != nil {
		return false
	}
	broken := 0
	packages.Visit(pkgs, nil, func(p *packages.Package) { broken += len(p.Errors) })
	return broken == 0
}

// WHY: the gates read the module and write nothing it holds, so they run at
// once, one per CPU: a check takes about its slowest gate, not their sum. A
// gate its owner turned off doesn't run, and says so. The first gate to
// need the change reads it.
func runGates(ctx context.Context, o Options, gs []gate) []Result {
	o.diff = sync.OnceValues(func() (guard.Diff, error) { return guard.Read(ctx, o.Dir, o.Base) })
	off, remarks, err := turnedOff(ctx, o)
	return parallel.Map(gs, runtime.NumCPU(), func(g gate) Result {
		var r Result
		switch {
		case err != nil:
			r = failed(err)
		case off[g.ID] != "":
			r = Result{Off: off[g.ID]}
		default:
			r = g.run(ctx, o)
		}
		r.ID, r.Gate, r.Title, r.Purpose, r.Remarks = g.ID, g.Name, g.Title, g.Purpose, slices.Concat(remarks, r.Remarks)
		return r
	})
}

// WHY: CI lists a pull request's jobs from its base's OffFile, and each
// job reads that one too, so a change can't turn off the gate that would
// fail it: it takes effect once merged. The guard checks the change's own
// file (see guardGate). Locally, the tree's decides.
func turnedOff(ctx context.Context, o Options) (map[string]string, []string, error) {
	if o.PullRequest {
		return offAt(ctx, o.Dir, o.Base)
	}
	off, err := TurnedOff(o.Dir)
	return off, nil, err
}

func perSystem(pattern string) []gate {
	var gs []gate
	for _, goos := range guard.Systems() {
		system := systemName(goos)
		gs = append(gs,
			gate{Gate{"golangci-lint-" + goos, "golangci-lint (" + goos + ")", "Lint (" + system + ")", "The code follows Rumblestrip's lint rules, built for " + system + "."}, lintFor(goos, pattern)},
			gate{Gate{"rumblestrip-vet-" + goos, "rumblestrip-vet (" + goos + ")", "Rumblestrip analyzers (" + system + ")", "The code follows Rumblestrip's own rules, built for " + system + "."}, vetFor(goos, pattern)})
	}
	return gs
}

func systemName(goos string) string {
	switch goos {
	case "linux":
		return "Linux"
	case "windows":
		return "Windows"
	}
	return goos
}

func gates(o Options) []gate {
	gs := perSystem("./...")
	gs = append(gs,
		gate{Gate{"go-arch-lint", "go-arch-lint", "Architecture", "Each module reaches the others through their contract only, and each program only wires them together."}, archGate},
		gate{Gate{"sweep", "sweep", "Sweep", "No code only tests reach, no name exported for its own package, no log message written twice, no domain rule copied outside the domain."}, sweepGate},
		gate{Gate{"deadcode", "deadcode", "Dead code", "No function the program never calls."}, deadcodeGate},
		gate{Gate{"nilaway", "nilaway", "Nil safety", "No nil value reaches a place that uses it."}, nilawayGate},
		gate{Gate{"dependencies", "dependencies", "Dependencies", "go.mod and go.sum are as go mod tidy writes them, and the code calls no function with a known vulnerability."}, dependenciesGate},
		gate{Gate{"go-test", "go test", "Tests", "Every test passes, but the spec's: Spec runs those. Each program starts, and each MCP server lists its tools."}, testGate},
		gate{Gate{"spec", "spec", "Spec", "Each built scenario passes, and fails once a value it expects is altered."}, specGate},
		gate{Gate{"guard", "guard", "Guard", "No check is switched off: no nolint comment, no skipped test, no build tag that hides a file. " +
			"A pull request over " + strconv.Itoa(guard.MaxProductionLines) + " lines of code or one module gets a note asking to split it."}, guardGate},
		gate{Gate{"docs", "docs", "Docs", "Each doc is reread against the code once a quarter of the code has changed since its last reread, two docs a change at most. AGENTS.md names only paths that exist, and each module's glossary defines each type of its domain."}, docsGate})
	gs = append(gs, fileGates()...)
	if o.Title != "" {
		gs = append(gs, gate{Gate{"title", "title", "Title", "The pull request's title is a conventional commit of " + strconv.Itoa(pr.MaxTitle) + " characters at most."}, titleGate})
	}
	return gs
}

func failed(err error) Result {
	return Result{Err: err}
}

// WHY: the log lists a gate's findings in the order of their lines, each
// once: a per-system gate finds most things on every system.
func unique(fs []finding.Finding) []finding.Finding {
	slices.SortFunc(fs, func(a, b finding.Finding) int { return strings.Compare(a.String(), b.String()) })
	return slices.CompactFunc(fs, func(a, b finding.Finding) bool { return a.String() == b.String() })
}

func rel(dir, file string) string {
	if r, ok := files.Rel(dir, file); ok {
		return r
	}
	return file
}

type at struct {
	file string
	line int
}
