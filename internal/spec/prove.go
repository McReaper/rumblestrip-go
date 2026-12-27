package spec

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/McReaper/rumblestrip-go/internal/platform/finding"
	"github.com/McReaper/rumblestrip-go/internal/platform/modcopy"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// Finding is a scenario that proves less than it says: what every gate
// finds.
type Finding = finding.Finding

// Prove checks that each built scenario can fail. Run alone, it must pass
// as written; run once more for each value its Then steps expect, that
// value altered, it must fail. A step that passes whatever it is told to
// expect checks nothing, and the owner who approved the scenario would be
// trusting a sentence. dir is the root of the module and of its git
// repository; the runs happen on a copy.
//
// added holds the lines a change adds to the files Reachable takes, by
// path: each one must be run by a scenario as written, or the change adds
// behaviour the owner never approved.
func Prove(ctx context.Context, dir string, added map[string][]int) (out []Finding, err error) {
	scenarios, err := Read(dir)
	if err != nil {
		return nil, err
	}
	var jobs []job
	for _, s := range scenarios {
		if !s.WIP {
			fs, js := plan(s)
			out, jobs = append(out, fs...), append(jobs, js...)
		}
	}
	if len(jobs) == 0 {
		return out, nil
	}
	work, err := modcopy.Copy(ctx, dir)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(work)) }()
	verdict, err := runAll(ctx, runner{work: work, added: added}, jobs)
	return append(out, verdict...), err
}

// WHY: one build of the spec's test serves every job; a build that fails is
// the change's to fix, reported in place of what the jobs would prove.
func runAll(ctx context.Context, r runner, jobs []job) ([]Finding, error) {
	bin, broken, err := buildSpec(ctx, r.work)
	switch {
	case err != nil:
		return nil, err
	case len(broken) > 0:
		return broken, nil
	case bin == "":
		return []Finding{{
			Rule: "spec-untested", Criterion: "T2", File: Dir, Subject: "features/ holds the spec but no test that runs it",
			Fix: "add the godog test that runs every feature file of the directory",
		}}, nil
	}
	r.bin = bin
	outs := r.all(ctx, jobs)
	out := verdicts(jobs, outs)
	if len(r.added) == 0 {
		return out, nil
	}
	reach, err := r.unreached(ctx, jobs, outs)
	return append(out, reach...), err
}

// WHY: only the scenarios as written count: a run with an altered value
// fails on purpose, and what it reached proves nothing the owner approved.
func (r runner) unreached(ctx context.Context, jobs []job, outs []outcome) (_ []Finding, err error) {
	var dirs []string
	for i, j := range jobs {
		if j.step < 0 && outs[i].passed {
			dirs = append(dirs, coverDir(r.runDir(i)))
		}
	}
	if len(dirs) == 0 {
		return nil, nil
	}
	root, err := os.OpenRoot(r.work)
	if err != nil {
		return nil, fmt.Errorf("read the scenarios' coverage: %w", err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	blocks, err := reachedBlocks(ctx, root, dirs)
	if err != nil {
		return nil, err
	}
	return unreached(root, blocks, r.added)
}

// WHY: a job runs one scenario, as written (step -1), or with the value one
// of its Then steps expects altered, so a verdict knows which.
type job struct {
	run   Scenario
	of    Scenario
	step  int
	value string
}

func plan(s Scenario) ([]Finding, []job) {
	var out []Finding
	jobs := []job{{run: s, of: s, step: -1}}
	for i, st := range s.Steps {
		if st.Kind != Then {
			continue
		}
		vs := values(st)
		if len(vs) == 0 {
			out = append(out, Finding{
				Rule: "spec-novalue", Criterion: "T2", File: s.File, Line: st.Line,
				Subject: "`Then " + st.Text + "` expects no value Rumblestrip can alter, so nothing shows it can fail",
				Fix:     "say what it expects, a quoted text or a number (Then it is refused with \"the limit is 80\")",
			})
		}
		for _, v := range vs {
			m := s
			m.Steps = append([]Step(nil), s.Steps...)
			m.Steps[i] = v.alter()
			jobs = append(jobs, job{run: m, of: s, step: i, value: v.raw})
		}
	}
	return out, jobs
}

type outcome struct {
	passed    bool
	undefined bool
	reason    string
	err       error
}

var compileError = regexp.MustCompile(`(?m)^(\S+\.go):(\d+):(?:\d+:)? (.+)$`)

// WHY: a spec whose steps don't compile is the change's to fix, not a gate
// that could not run: its compiler errors are findings, at their lines.
func buildSpec(ctx context.Context, work string) (string, []Finding, error) {
	bin := filepath.Join(work, "rumblestrip-spec.test")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	out, err := run.Command(ctx, work, "go", "test", "-c", "-o", bin, "./"+Dir)
	if err != nil {
		return "", nil, err
	}
	// WHY: with no Go file left in features/, go test has no package to build.
	if out.Code != 0 && !strings.Contains(string(out.Stderr), "no Go files") {
		return "", compileFindings(string(out.Stdout) + string(out.Stderr)), nil
	}
	if _, err := os.Stat(bin); errors.Is(err, fs.ErrNotExist) {
		return "", nil, nil
	}
	return bin, nil, nil
}

func compileFindings(text string) []Finding {
	var out []Finding
	for _, m := range compileError.FindAllStringSubmatch(text, -1) {
		line, err := strconv.Atoi(m[2])
		if err != nil {
			continue
		}
		out = append(out, Finding{
			Rule: "spec-build", Criterion: "T2", File: filepath.ToSlash(m[1]), Line: line,
			Subject: "the spec's steps don't compile: " + m[3], Fix: "fix the code, which Tests reports too",
		})
	}
	if len(out) == 0 {
		first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
		out = append(out, Finding{Rule: "spec-build", Criterion: "T2", File: Dir, Subject: "the spec's steps don't compile: " + strings.TrimSpace(first)})
	}
	return out
}

// WHY: each run gets a directory of its own beside features/, holding
// features/'s other files and the one scenario, so the test finds what it
// reads at the same relative paths and the runs don't see each other.
// WHY: the runs share the module's copy and the spec's test, built once.
// WHY: with lines to reach, the runs as written build the program with
// -cover.
type runner struct {
	work, bin string
	added     map[string][]int
}

func (r runner) runDir(i int) string {
	return filepath.Join(r.work, fmt.Sprintf(".rumblestrip-spec-%d", i))
}

func coverDir(run string) string { return filepath.Join(run, ".cover") }

func (r runner) all(ctx context.Context, jobs []job) []outcome {
	out := make([]outcome, len(jobs))
	next := make(chan int)
	var wg sync.WaitGroup
	for range max(1, runtime.NumCPU()/2) {
		wg.Go(func() {
			for i := range next {
				out[i] = r.one(ctx, i, jobs[i])
			}
		})
	}
	for i := range jobs {
		next <- i
	}
	close(next)
	wg.Wait()
	return out
}

var (
	ansi      = regexp.MustCompile("\x1b\\[[0-9;]*m")
	undefined = regexp.MustCompile(`\b\d+ undefined\b`)
	stepError = regexp.MustCompile(`(?m)^\s+Error: (.+)$`)
)

// WHY: godog lists each failed step again under "--- Failed steps:", with
// its error: the first one is why the scenario failed.
func failedStep(text string) string {
	_, failed, ok := strings.Cut(text, "--- Failed steps:")
	if !ok {
		return ""
	}
	if m := stepError.FindStringSubmatch(failed); m != nil {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// WHY: GOFLAGS reaches the go build the spec's test runs, and the program
// it builds writes its counters to GOCOVERDIR, which it inherits.
func (r runner) one(ctx context.Context, i int, j job) outcome {
	dir, s := r.runDir(i), j.run
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(filepath.Dir(dir), Dir))); err != nil {
		return outcome{err: fmt.Errorf("prepare a run of %q: %w", s.Name, err)}
	}
	if err := removeFeatures(dir); err != nil {
		return outcome{err: err}
	}
	if err := os.WriteFile(filepath.Join(dir, "scenario.feature"), []byte(s.Gherkin()), 0o600); err != nil {
		return outcome{err: fmt.Errorf("prepare a run of %q: %w", s.Name, err)}
	}
	var env []string
	if len(r.added) > 0 && j.step < 0 {
		if err := os.Mkdir(coverDir(dir), 0o700); err != nil {
			return outcome{err: fmt.Errorf("prepare a run of %q: %w", s.Name, err)}
		}
		env = []string{"GOFLAGS=" + strings.TrimSpace(os.Getenv("GOFLAGS")+" -cover"), "GOCOVERDIR=" + coverDir(dir)}
	}
	res, err := run.Run(ctx, run.Cmd{Dir: dir, Env: env, Argv: []string{r.bin, "-test.timeout=5m"}})
	if err != nil {
		return outcome{err: err}
	}
	text := ansi.ReplaceAllString(string(res.Stdout)+string(res.Stderr), "")
	return outcome{passed: res.Code == 0, undefined: res.Code != 0 && undefined.MatchString(text), reason: failedStep(text)}
}

func removeFeatures(dir string) (err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("prepare a run: %w", err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	return fs.WalkDir(root.FS(), ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || path.Ext(p) != ".feature" {
			return err
		}
		return root.Remove(p)
	})
}

func verdicts(jobs []job, outs []outcome) []Finding {
	var out []Finding
	alone := map[string]bool{}
	for i, j := range jobs {
		o := outs[i]
		key := fmt.Sprintf("%s:%d", j.of.File, j.of.Line)
		if f, ok := verdict(j, o, alone[key]); ok {
			out = append(out, f)
		}
		alone[key] = alone[key] || j.step < 0 && !o.passed && o.err == nil
	}
	return out
}

// WHY: a run that couldn't happen says why; a scenario that fails alone
// says so once, and its altered steps, which fail with it, say nothing.
func verdict(j job, o outcome, failsAlone bool) (Finding, bool) {
	f := Finding{Criterion: "T2", File: j.of.File, Line: j.of.Line}
	switch {
	case o.err != nil:
		f.Rule, f.Subject = "spec-run", strings.TrimSpace(o.err.Error())
	case j.step < 0 && !o.passed:
		f.Rule, f.Subject = "spec-fails", aloneMessage(j.of.Name, o.reason)
	case j.step < 0 || failsAlone || !o.passed && !o.undefined:
		return Finding{}, false
	case o.passed:
		st := j.of.Steps[j.step]
		f.Rule, f.Line, f.Fix = "spec-vacuous", st.Line, "the step checks nothing of that value; make it fail when the value differs"
		f.Subject = fmt.Sprintf("`Then %s` still passes when it expects %q instead of %q", st.Text, altered(j.value), j.value)
	default:
		st := j.of.Steps[j.step]
		f.Rule, f.Line, f.Fix = "spec-pattern", st.Line, "match the value with a pattern that takes any value, like \"([^\"]*)\" or (\\d+)"
		f.Subject = fmt.Sprintf("with %q instead of %q, `Then %s` matches no step definition, so Rumblestrip can't show the step checks it", altered(j.value), j.value, st.Text)
	}
	return f, true
}

// WHY: a scenario fails alone either because the program doesn't do what it
// says yet, or because it leans on what another scenario left behind; the
// step's error tells which, so it comes first.
func aloneMessage(name, reason string) string {
	if reason == "" {
		reason = "godog named no failed step"
	}
	return fmt.Sprintf("%q fails: %s. Make the program do what it says, or the scenario set up all it needs: Rumblestrip runs each one alone", name, reason)
}
