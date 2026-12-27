package sweep

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/golangci/dupl/lib"
	"github.com/golangci/dupl/printer"
	"golang.org/x/tools/go/packages"

	"github.com/McReaper/rumblestrip-go/internal/analyzers/layout"
	"github.com/McReaper/rumblestrip-go/internal/platform/files"
)

// CopyThreshold is the size, in syntax units, from which dupl calls two
// pieces of code a copy: the threshold golangci.yml gives dupl.
const CopyThreshold = 35

// WHY: golangci-lint runs dupl one package at a time, so a copy across two
// packages never reaches it. Two slices may repeat logic: each changes for
// its own reasons. A rule of the domain copied outside it is a rule with
// two homes, and the copies drift. dupl's own engine, over every
// production file of the module, finds it.
func domainCopies(dir string, loads [][]*packages.Package) ([]Finding, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("domain copies: %w", err)
	}
	issues, err := lib.Run(productionFiles(loads), CopyThreshold)
	if err != nil {
		return nil, fmt.Errorf("domain copies: %w", err)
	}
	var out []Finding
	for _, group := range cloneGroups(issues) {
		out = append(out, copiesOfDomain(root, group)...)
	}
	return out, nil
}

// WHY: the copy outside the domain is the one to go, so each such copy is
// reported, with the domain's copy to call instead.
func copiesOfDomain(root string, group []printer.Clone) []Finding {
	inDomain := func(c printer.Clone) bool {
		rel, ok := files.Rel(root, filepath.Dir(c.Filename()))
		return ok && layout.IsDomainPath(rel)
	}
	i := slices.IndexFunc(group, inDomain)
	if i < 0 {
		return nil
	}
	rule := group[i]
	home := rule.Filename()
	if rel, ok := files.Rel(root, home); ok {
		home = rel
	}
	var out []Finding
	for _, c := range slices.DeleteFunc(slices.Clone(group), inDomain) {
		out = append(out, Finding{
			Rule: "domain-copy", Criterion: "M4", File: c.Filename(), Line: c.LineStart(), Fix: "call the domain, the one home of its rules",
			Subject: fmt.Sprintf("lines %d-%d copy %s:%d-%d, a rule of the domain", c.LineStart(), c.LineEnd(), home, rule.LineStart(), rule.LineEnd()),
		})
	}
	return out
}

// WHY: every system's files count, a Windows-only one included, and no
// test: a test may restate what it checks. A package one system builds
// alone is in that system's load only, so every load counts.
func productionFiles(loads [][]*packages.Package) []string {
	var out []string
	for _, p := range slices.Concat(loads...) {
		if p.Module != nil && p.Module.Main && !isTestVariant(p) {
			out = append(out, slices.Concat(p.GoFiles, p.IgnoredFiles)...)
		}
	}
	out = slices.DeleteFunc(out, func(f string) bool { return !strings.HasSuffix(f, ".go") || strings.HasSuffix(f, "_test.go") })
	slices.Sort(out)
	return slices.Compact(out)
}

// WHY: dupl links each copy of a group to the next, in a ring; following
// the links gives the whole group back.
func cloneGroups(issues []printer.Issue) [][]printer.Clone {
	key := func(c printer.Clone) string { return fmt.Sprintf("%s:%d-%d", c.Filename(), c.LineStart(), c.LineEnd()) }
	group := map[string]int{}
	groups := make([][]printer.Clone, 0, len(issues))
	for _, is := range issues {
		g, okFrom := group[key(is.From)]
		if !okFrom {
			g = len(groups)
			groups = append(groups, []printer.Clone{is.From})
			group[key(is.From)] = g
		}
		if _, ok := group[key(is.To)]; !ok {
			group[key(is.To)] = g
			groups[g] = append(groups[g], is.To)
		}
	}
	return groups
}
