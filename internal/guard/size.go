package guard

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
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

const rumblestrip = "github.com/McReaper/rumblestrip-go"

// WHY: the owner reads the spec, not the code (ADR 9), so approving a big
// change read nothing: the agent splits it, and a stack keeps each part on
// the one below. A change that can't be split is the owner's call: only
// they turn a gate off.
const split = "split it into pull requests within the limit, each on the branch of the one below, stacked with gh stack link; " +
	"if it can't be split, stop and ask the owner, who alone can turn the guard off in .rumblestrip/gates.json"

func size(d Diff) []Finding {
	lines, modules := measure(d)
	var out []Finding
	if lines > MaxProductionLines {
		out = append(out, Finding{"size-lines", "", 0, fmt.Sprintf(
			"T3: this change touches %d production lines, the limit is %d: %s", lines, MaxProductionLines, split)})
	}
	if len(modules) > MaxModules {
		out = append(out, Finding{"size-modules", "", 0, fmt.Sprintf(
			"T3/E2: this change touches %d modules (%s), the limit is %d: %s", len(modules), strings.Join(modules, ", "), MaxModules, split)})
	}
	return out
}

// WHY: Rumblestrip itself is laid out by command, not by module (ADR 11),
// and its cases and its template are apps it judges, each a Go module of
// its own: its size is its own code's lines, in no module.
func measure(d Diff) (lines int, modules []string) {
	own := d.Module == rumblestrip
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
