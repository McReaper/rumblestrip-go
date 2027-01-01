package check

import (
	"context"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/finding"
	"github.com/McReaper/rumblestrip-go/internal/platform/git"
)

// WHY: these gates point at lines. On a pull request, a line the change
// leaves as it was fails nothing there: the nightly run judges the whole
// code (ADR 15).
func byLine(gate string) bool {
	switch gate {
	case "golangci-lint", "rumblestrip-vet", "go-arch-lint", "sweep", "deadcode", "nilaway",
		"actionlint", "zizmor", "shellcheck", "psscriptanalyzer":
		return true
	}
	return false
}

// WHY: a finding on a line counts when the change adds or modifies that
// line, one on a whole file when the change touches the file, and one on
// no place always. The diff names files from the repository's root, a
// finding from its module's. A change git can't read, with no base to
// compare, keeps every finding: the whole code is judged, never less.
func changedLines(ctx context.Context, o Options, r Result) Result {
	d, err := o.diff()
	if err != nil {
		return r
	}
	prefix, err := git.Run(ctx, o.Dir, "rev-parse", "--show-prefix")
	if err != nil {
		return r
	}
	added := d.AddedLines(func(string) bool { return true })
	r.Findings = slices.DeleteFunc(r.Findings, func(f finding.Finding) bool {
		lines, touched := added[strings.TrimSpace(prefix)+f.File]
		return f.Line == 0 && !touched || f.Line > 0 && !slices.Contains(lines, f.Line)
	})
	return r
}
