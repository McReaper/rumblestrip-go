package guard

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/pin"
)

var moduleOf = regexp.MustCompile(`^((?:[^/]+/)*?internal/([^/]+))/`)

// Module returns the directory and the name of the module p belongs to:
// the first internal/<name>/ in its path, internal/platform/ excepted,
// which every module shares.
func Module(p string) (dir, name string, ok bool) {
	m := moduleOf.FindStringSubmatch(p)
	if m == nil || m[2] == "platform" {
		return "", "", false
	}
	return m[1], m[2], true
}

// WHY: a small pull request is easier to review, by a person or an agent,
// and a failure in it easier to trace. The size fails nothing: the agent
// splits a big change when it can, and a stack keeps each part on the one
// below.
const split = "nothing fails, but split it into pull requests within the limit when you can, each on the branch of the one below, stacked with gh stack link"

func size(d Diff) []Finding {
	lines, modules := measure(d)
	var out []Finding
	if lines > MaxProductionLines {
		out = append(out, Finding{Rule: "size-lines", Criterion: "T3", Fix: split, Subject: fmt.Sprintf(
			"this change touches %d production lines, the limit is %d", lines, MaxProductionLines)})
	}
	if len(modules) > MaxModules {
		out = append(out, Finding{Rule: "size-modules", Criterion: "T3/E2", Fix: split, Subject: fmt.Sprintf(
			"this change touches %d modules (%s), the limit is %d", len(modules), strings.Join(modules, ", "), MaxModules)})
	}
	return out
}

// WHY: Rumblestrip itself is laid out by command, not by module (ADR 11),
// and its cases and its template are apps it judges, each a Go module of
// its own: its size is its own code's lines, in no module.
func measure(d Diff) (lines int, modules []string) {
	own := d.Module == pin.Module
	for _, f := range d.Files {
		if !isProduction(f.Path) || own && isFixture(f.Path) {
			continue
		}
		lines += len(f.Added) + f.Removed
		if _, m, ok := Module(f.Path); ok && !own && !slices.Contains(modules, m) {
			modules = append(modules, m)
		}
	}
	return lines, modules
}

func isFixture(p string) bool {
	return strings.HasPrefix(p, "proof/cases/") || strings.HasPrefix(p, "template/")
}

func isProduction(p string) bool {
	return path.Ext(p) == ".go" && !isTestFile(p) && !isGeneratedPath(p)
}
