package check

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/lint"
	"github.com/McReaper/rumblestrip-go/internal/platform/files"
	"github.com/McReaper/rumblestrip-go/internal/platform/finding"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
	"github.com/McReaper/rumblestrip-go/internal/pr"
	"github.com/McReaper/rumblestrip-go/internal/spec"
	"github.com/McReaper/rumblestrip-go/internal/sweep"
)

// WHY: the config is Rumblestrip's, embedded, written for each run: an app's
// own copy, which an agent could weaken, is never read. Each target system's
// lint runs beside the other gates, the other system's lint included, which
// golangci-lint refuses unless told.
func lintFor(goos, pattern string) func(context.Context, Options) Result {
	return func(ctx context.Context, o Options) (r Result) {
		config, err := files.WriteTemp("rumblestrip-golangci-*.yml", lint.Config)
		if err != nil {
			return failed(fmt.Errorf("write the lint config: %w", err))
		}
		defer func() {
			if err := os.Remove(config); err != nil && r.Err == nil {
				r.Err = fmt.Errorf("remove the lint config: %w", err)
			}
		}()
		out, err := run.Run(ctx, run.Cmd{Dir: o.Dir, Env: []string{"GOOS=" + goos}, Argv: []string{
			"golangci-lint", "run", "--config", config, "--allow-parallel-runners", "--output.text.print-issued-lines=false", "--show-stats=false", pattern,
		}})
		return ran{out, err}.result(1, nonEmpty(out.Stdout))
	}
}

func sweepGate(_ context.Context, o Options) Result {
	fs, err := sweep.Check(o.Dir, guard.Systems())
	if err != nil {
		return failed(err)
	}
	lines := make([]string, 0, len(fs))
	for _, f := range fs {
		lines = append(lines, position(o.Dir, at{f.File, f.Line}, f.Rule+": "+f.Message))
	}
	return found(lines)
}

// WHY: what is the owner's to approve is a note, for the review sheet; a
// pull request's rules need its own base, so they wait for CI (see
// guard.Blocking). A pull request's own OffFile is read only once merged,
// so it is checked here: a gate it can't turn off fails it now.
func guardGate(ctx context.Context, o Options) Result {
	_, all, err := guard.Run(ctx, guard.Change{Dir: o.Dir, Base: o.Base})
	if err != nil {
		return failed(err)
	}
	r := Result{}
	if _, err := TurnedOff(o.Dir); err != nil && o.PullRequest {
		r.Findings = append(r.Findings, finding.Finding{Rule: "gates", File: OffFile, Subject: err.Error()})
	}
	for _, f := range all {
		if f.NeedsApproval() {
			r.Notes = append(r.Notes, read([]string{guardLine(f)})...)
		}
	}
	for _, f := range guard.Blocking(all, o.PullRequest) {
		r.Findings = append(r.Findings, read([]string{guardLine(f)})...)
	}
	return r
}

func guardLine(f guard.Finding) string {
	return fmt.Sprintf("%s:%d: %s: %s", f.File, f.Line, f.Rule, f.Message)
}

func titleGate(_ context.Context, o Options) Result {
	return Result{Findings: read(pr.TitleProblems(o.Title))}
}

func nonEmpty(text []byte) []string {
	var lines []string
	for l := range strings.Lines(string(text)) {
		if l = strings.TrimRight(l, "\r\n"); l != "" && !strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "\t") {
			lines = append(lines, l)
		}
	}
	return lines
}

func specGate(ctx context.Context, o Options) Result {
	d, err := guard.Read(ctx, o.Dir, o.Base)
	if err != nil {
		return failed(err)
	}
	fs, err := spec.Prove(ctx, o.Dir, d.AddedLines(spec.Reachable))
	if err != nil {
		return failed(err)
	}
	return found(spec.Lines(fs))
}
