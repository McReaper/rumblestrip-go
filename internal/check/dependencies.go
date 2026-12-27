package check

import (
	"context"
	"errors"
	"strconv"

	"github.com/McReaper/rumblestrip-go/internal/platform/finding"
	"github.com/McReaper/rumblestrip-go/internal/platform/gomod"
)

// WHY: go.mod and go.sum are what the app depends on. One gate judges
// them, so CI pays one job for both: what go mod tidy would change, and the
// known vulnerabilities the code calls.
func dependenciesGate(ctx context.Context, o Options) Result {
	tidy, vuln := tidyGate(ctx, o), vulnGate(ctx, o)
	return Result{Findings: append(tidy.Findings, vuln.Findings...), Err: errors.Join(tidy.Err, vuln.Err)}
}

func tidyGate(ctx context.Context, o Options) Result {
	changes, err := gomod.Tidy(ctx, o.Dir)
	if err != nil {
		return failed(err)
	}
	fs := make([]finding.Finding, 0, len(changes))
	for _, c := range changes {
		line, what := c.Line, "removes this line"
		switch {
		case c.Added && c.Line == 0:
			line, what = 1, "adds a line above this one"
		case c.Added:
			what = "adds a line below this one"
		}
		fs = append(fs, finding.Finding{Rule: "tidy", Criterion: "M8", File: c.File, Line: line, Subject: "go mod tidy " + what + ": " + strconv.Quote(c.Text)})
	}
	return Result{Findings: unique(fs)}
}
