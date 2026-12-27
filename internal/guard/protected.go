package guard

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/pin"
	"github.com/McReaper/rumblestrip-go/internal/staledocs"
)

var (
	// WHY: go.mod allows a comment at the end of a line. Without room for
	// it, "go 1.27.0 // needed" would move the compiler unseen.
	goLine      = regexp.MustCompile(`^(go|toolchain)\s+([^\s/]+)\s*(?://.*)?$`)
	requirement = regexp.MustCompile(`^(?:require\s+)?([\w.~/-]+\.[\w.~/-]+)\s+v\S+`)
	// WHY: past v1, a module's major version is part of its path: /v43, or
	// .v3 on gopkg.in. The module the app had, at a new major, is a bump.
	majorSuffix = regexp.MustCompile(`[/.]v[0-9]+$`)
)

// Harness is what tells the agent how to work and the merge check how to
// judge it: a change to it is the owner's to approve. An app's CODEOWNERS
// names the same paths, so GitHub holds them even if the check is broken.
// A path ending in / is a directory from the root, and one starting with
// **/ a file of that name in any directory.
//
// WHY: a module's glossary is the agent's: it says what the code's types
// are, a test checks it names each one, and the Docs check has it reread.
// Held for the owner, a fix to it would make a change that needs nothing
// else of them wait for them.
//
// WHY: .gitattributes tells git, and each tool that reads the repository
// through it, how to read the files of its directory: a line like "*.go
// -diff" hides the code from a diff, in any directory.
//
// WHY: a go.work changes what go builds, and shellcheck, gitleaks, zizmor
// and PSScriptAnalyzer each read a file of settings that can silence them,
// where they find one. The checks read none, save the .gitleaksignore
// gitleaks always reads. The agent's own tools may read them all.
func Harness() []string {
	return []string{
		".github/", ".claude/", ".rumblestrip/", "AGENTS.md", "CLAUDE.md", "docs/adr/", "**/.gitattributes",
		"renovate.json", "renovate.json5", ".renovaterc", ".renovaterc.json", ".renovaterc.json5",
		"**/go.work", "**/.shellcheckrc", "**/shellcheckrc", ".gitleaks.toml", ".gitleaksignore",
		"zizmor.yml", "zizmor.yaml", "**/PSScriptAnalyzerSettings.psd1",
	}
}

// Free lists the files of the harness the agent changes without the
// owner: the rereads of the docs, which a change records as it rereads
// them. A line that leaves a doc out of them is still the owner's.
func Free() []string {
	return []string{staledocs.File}
}

func isHarness(p string) bool {
	if slices.Contains(Free(), p) {
		return false
	}
	for _, h := range Harness() {
		name, anywhere := strings.CutPrefix(h, "**/")
		switch {
		case anywhere && path.Base(p) == name, strings.HasSuffix(h, "/") && strings.HasPrefix(p, h), p == h:
			return true
		}
	}
	return false
}

// WHY: the owner reads the spec, not the code, so a change to a test of
// the code is the machines' to judge (mutation, the spec's own proof);
// what stays theirs is what no test can judge: the spec, the harness, what
// the module depends on and the compiler it builds with.
func protected(f File) []Finding {
	var out []Finding
	if isHarness(f.Path) || f.OldPath != "" && isHarness(f.OldPath) {
		out = append(out, harnessChange(f))
	}
	if path.Base(f.Path) == "go.mod" && f.Status != 'D' {
		out = append(out, goModChanges(f)...)
	}
	if f.Path == staledocs.File {
		out = append(out, rereadSkips(f)...)
	}
	return out
}

// WHY: a change that only moves Rumblestrip's pin is a new version of the
// rules that judge the app: the owner reads which, approves it, and merges
// it, as Rumblestrip's App may not change the CI.
func harnessChange(f File) Finding {
	if v := pinnedRelease(f); v != "" {
		return Finding{
			Rule: "protected-harness", Criterion: "T2", File: f.Path, Subject: "Rumblestrip moves to " + v,
			Fix: "a new version changes the rules that judge the app, so the owner approves it and merges it, as Rumblestrip may not change the CI",
		}
	}
	return Finding{
		Rule: "protected-harness", Criterion: "T2", File: f.Path, Subject: harnessKind(f.Path) + " " + statusWord(f.Status),
		Fix: "the harness tells the agent how to work and the CI how to judge, so the owner approves a change to it before merge",
	}
}

// WHY: Renovate moves the pin and the release its comment names; a
// change that does anything else to the caller is read as any other.
func pinnedRelease(f File) string {
	if f.Status != 'M' || !strings.HasPrefix(f.Path, ".github/workflows/rumblestrip") || len(f.Added) == 0 {
		return ""
	}
	for _, l := range f.Gone {
		if _, ok := pin.ReadLine(l); !ok {
			return ""
		}
	}
	version := ""
	for _, l := range f.Added {
		p, ok := pin.ReadLine(l.Text)
		if !ok {
			return ""
		}
		version = cmp.Or(p.Tag, p.Commit[:12])
	}
	return version
}

// WHY: what the agent stops rereading would rot unseen, so leaving a doc
// out is the owner's call, like the harness; rereading one is not.
func rereadSkips(f File) []Finding {
	var out []Finding
	for _, l := range f.Added {
		if r, err := staledocs.ParseLine(l.Text); err == nil && r.Skip {
			out = append(out, Finding{
				Rule: "protected-reread-skip", Criterion: "T2", File: f.Path, Line: l.N, Subject: r.Doc + " left out of the docs to reread",
				Fix: "a doc no one rereads goes stale, so the owner approves leaving one out",
			})
		}
	}
	return out
}

func harnessKind(p string) string {
	switch {
	case strings.HasPrefix(p, ".github/"):
		return "the CI or the code owners"
	case p == GatesFile:
		return "the checks the owner turned off"
	case strings.HasPrefix(p, ".claude/") || strings.HasPrefix(p, ".rumblestrip/"):
		return "the agent's settings"
	case p == "AGENTS.md" || p == "CLAUDE.md":
		return "the agent's instructions"
	case strings.HasPrefix(p, "renovate.json") || strings.HasPrefix(p, ".renovaterc"):
		return "the dependency updates' settings"
	case path.Base(p) == ".gitattributes":
		return "how git reads each file"
	case path.Base(p) == "go.work":
		return "the Go workspace"
	case strings.HasPrefix(p, "docs/adr/"):
		return "a decision record"
	}
	return "a checker's settings"
}

func statusWord(s byte) string {
	switch s {
	case 'A':
		return "added"
	case 'D':
		return "deleted"
	case 'R':
		return "renamed"
	}
	return "changed"
}

func isTestFile(p string) bool {
	return strings.HasSuffix(p, "_test.go") || strings.Contains("/"+p, "/testdata/")
}

func goModChanges(f File) []Finding {
	return append(goLineChanges(f), newDependencies(f)...)
}

// WHY: the guard tells Rumblestrip from an app by the root module's path,
// as the base has it: renamed Rumblestrip, an app would count its size in
// no module and leave out its template/. A rename is the owner's to
// approve, and the sheet says when it lifts the size limit.
func renamed(d Diff) []Finding {
	if d.HeadModule == "" || d.HeadModule == d.Module {
		return nil
	}
	what := "the module line moves to " + d.HeadModule
	if d.HeadModule == pin.Module {
		what += ", Rumblestrip's own path, and approving it lifts the size limit, since Rumblestrip judges its own size"
	}
	return []Finding{{
		Rule: "protected-gomod", Criterion: "T2", File: "go.mod", Subject: what,
		Fix: "the module's path tells the guard which rules apply, so the owner approves a rename before merge",
	}}
}

const goLineWhy = "the go and toolchain lines choose the compiler and the language, so the owner approves a move before merge, and a dependency bump must not move them by itself"

// WHY: without its toolchain line, an app builds with whatever Go runs,
// and without its go line, with Go 1.16's language. A line the change
// removes, and doesn't add back, moves the compiler as an added one does.
func goLineChanges(f File) []Finding {
	var out []Finding
	moves := func(line int, subject string) {
		out = append(out, Finding{Rule: "protected-gomod", Criterion: "M8", File: f.Path, Line: line, Subject: subject, Fix: goLineWhy})
	}
	added := map[string]bool{}
	for _, l := range f.Added {
		if g := goLine.FindStringSubmatch(strings.TrimSpace(l.Text)); g != nil {
			added[g[1]] = true
			moves(l.N, "the "+g[1]+" line moves to "+g[2])
		}
	}
	for _, l := range f.Gone {
		if g := goLine.FindStringSubmatch(strings.TrimSpace(l)); g != nil && !added[g[1]] {
			moves(0, "the "+g[1]+" line, "+g[2]+", is removed")
		}
	}
	return out
}

func newDependencies(f File) []Finding {
	had := map[string]bool{}
	for _, l := range f.Gone {
		if m := requirement.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
			had[majorSuffix.ReplaceAllString(m[1], "")] = true
		}
	}
	var out []Finding
	for _, l := range f.Added {
		t := strings.TrimSpace(l.Text)
		m := requirement.FindStringSubmatch(t)
		if m != nil && !had[majorSuffix.ReplaceAllString(m[1], "")] && !strings.Contains(t, "// indirect") {
			out = append(out, Finding{
				Rule: "protected-dependency", Criterion: "M8", File: f.Path, Line: l.N, Subject: "a new dependency, " + m[1],
				Fix: "what the app depends on is the owner's call, bumping one it has is not",
			})
		}
	}
	return out
}
