package guard

import (
	"context"
	"fmt"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/spec"
)

const specDir = spec.Dir + "/"

// SpecChanges returns what the change from base to the working tree of the
// repository at dir does to the spec.
//
// WHY: the spec is read at base's tip, not at the merge base: the question
// is what merging changes on base, and a branch stacked on a spec branch
// that has merged since holds that spec already.
func SpecChanges(ctx context.Context, dir, base string) ([]spec.Change, error) {
	before, err := spec.ReadAt(ctx, dir, base)
	if err != nil {
		return nil, err
	}
	after, err := spec.Read(dir)
	if err != nil {
		return nil, err
	}
	return spec.Changes(before, after), nil
}

func specChanges(ctx context.Context, dir, base string) ([]Finding, error) {
	cs, err := SpecChanges(ctx, dir, base)
	if err != nil {
		return nil, err
	}
	out := make([]Finding, 0, len(cs))
	for _, c := range cs {
		out = append(out, Finding{
			Rule: "protected-spec", Criterion: "T2", File: c.File, Line: c.Line, Subject: fmt.Sprintf("the spec changes, scenario %q %s", c.Name, c.Kind),
			Fix: "the owner approves the spec; building a scenario, removing its @wip tag, is free",
		})
	}
	return out, nil
}

// WHY: the owner reads a pull request that changes the spec, and not one
// that doesn't. Code beside the spec would merge on the spec's approval,
// unread. Only a pull request's own base tells what it holds: locally, a
// branch holds the spec branch below it in its stack (see PullRequestOnly).
func specAlone(d Diff, spec []Finding) []Finding {
	if len(spec) == 0 {
		return nil
	}
	var outside []string
	for _, f := range d.Files {
		if !strings.HasPrefix(f.Path, specDir) {
			outside = append(outside, f.Path)
		}
	}
	if len(outside) == 0 {
		return nil
	}
	others := ""
	if len(outside) > 1 {
		others = fmt.Sprintf(" and %d other files", len(outside)-1)
	}
	return []Finding{{
		Rule: "spec-alone", Criterion: "T3", File: outside[0], Subject: "the spec changes, and so does " + outside[0] + others,
		Fix: "the owner reads a pull request that changes the spec, so it changes nothing else; put the spec and its steps on a branch of their own, below this one in a stack",
	}}
}
