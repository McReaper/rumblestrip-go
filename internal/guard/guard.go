package guard

import (
	"context"
	"errors"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/finding"
)

// Finding is one rule a change breaks, or a change for the owner: what
// every gate finds.
type Finding = finding.Finding

// Limits past which a change gets a note asking to split it.
const (
	MaxProductionLines = 400
	MaxModules         = 1
)

// Check returns every rule d breaks that its lines show: bypasses, which
// block everywhere, protected changes, which need a code owner's approval
// before merge (see NeedsApproval), and the size, a note on a pull
// request (see Warns). A key or an env file committed is
// gitleaks', with Rumblestrip's rules.
func Check(d Diff) []Finding {
	var out []Finding
	for _, f := range d.Files {
		out = append(out, bypasses(f)...)
		out = append(out, protected(f)...)
	}
	return append(append(out, size(d)...), renamed(d)...)
}

// Change is the change Run reads, from Base to the working tree of the git
// repository at Dir, the module's root. With ToolsFile, ListTools's output
// where the programs could run, Run runs none of the change's code.
type Change struct {
	Dir, Base, ToolsFile string
}

// Run reads c and returns it with every rule it breaks (see Judge).
func Run(ctx context.Context, c Change) (Diff, []Finding, error) {
	d, err := Read(ctx, c.Dir, c.Base)
	if err != nil {
		return Diff{}, nil, err
	}
	fs, err := Judge(ctx, c, d)
	if err != nil {
		return Diff{}, nil, err
	}
	return d, fs, nil
}

// Judge returns every rule d, the change Read read from c, breaks: Check's,
// and what it does to the gates the owner turned off, the spec, its steps,
// the libraries' API, the program's powers over the world and its MCP
// tools, which need the repository to read.
//
// WHY: the libraries' API, the powers and the tools are each compared with
// the base's: its tree is extracted once, by the first that needs it, and
// removed once all are read.
func Judge(ctx context.Context, c Change, d Diff) (out []Finding, err error) {
	out, err = checkTree(ctx, c.Dir, d)
	if err != nil {
		return nil, err
	}
	specs, err := specChanges(ctx, c.Dir, c.Base)
	if err != nil {
		return nil, err
	}
	specs = append(specs, stepChanges(c.Dir, d.Files)...)
	r := &reading{Change: c, d: d}
	defer func() { err = errors.Join(err, r.remove()) }()
	api, err := apiChanges(ctx, r)
	if err != nil {
		return nil, err
	}
	caps, err := capabilityChanges(ctx, r)
	if err != nil {
		return nil, err
	}
	tools, err := toolChanges(ctx, r)
	if err != nil {
		return nil, err
	}
	out = append(append(out, specs...), specAlone(d, specs)...)
	return append(append(append(out, api...), caps...), tools...), nil
}

// NeedsApproval reports whether f is a change the owner may approve rather
// than a rule broken: the spec, the harness, a dependency or the go line, a
// library's API, a new power over the world, or an MCP tool.
func NeedsApproval(f Finding) bool {
	return strings.HasPrefix(f.Rule, "protected-")
}

// PullRequestOnly reports whether f judges a pull request, which only a
// run against its own base can tell: CI's. Locally, a branch also holds the
// branches below it in its stack: the spec's, or the parts a big change
// was split into.
func PullRequestOnly(f Finding) bool {
	return f.Rule == "spec-alone" || strings.HasPrefix(f.Rule, "size-")
}

// Informs reports whether f is for the owner to read on the sheet, and
// neither waits for them nor blocks: an MCP tool's new words.
func Informs(f Finding) bool {
	return strings.HasPrefix(f.Rule, "info-")
}

// Warns reports whether f is a note for the agent, which fails nothing:
// a pull request over the size, which it splits when it can.
func Warns(f Finding) bool {
	return strings.HasPrefix(f.Rule, "size-")
}

// Blocking returns the findings that fail the guard: the broken rules.
// What is the owner's to approve never does, here or in CI: the review
// sheet's job holds the merge for it, through the owner's approval status.
// A pull request's rules block only with pullRequest: when fs judges a
// pull request against its own base, as CI does.
func Blocking(fs []Finding, pullRequest bool) []Finding {
	var out []Finding
	for _, f := range fs {
		if !NeedsApproval(f) && !Informs(f) && !Warns(f) && (pullRequest || !PullRequestOnly(f)) {
			out = append(out, f)
		}
	}
	return out
}

var (
	suppression = regexp.MustCompile(`//\s*nolint\b|#nosec\b|//lint:(file-)?ignore\b`)
	// WHY: no flag makes shellcheck ignore its disable directive, which
	// holds in a script of any name, a git hook say: it is refused in any
	// file. Written so that this line holds none.
	shellSuppression = regexp.MustCompile(`#\s*shellcheck\s.*\bdisable=`)
	// WHY: nor PSScriptAnalyzer its suppression attribute, whose type name
	// PowerShell reads in any case, in a script. gitleaks and zizmor always
	// run told to ignore their own comments, so a line naming one is none.
	psSuppression = regexp.MustCompile(`(?i)\[[^\]]*SuppressMessage(Attribute)?\s*\(`)
	hidingDir     = regexp.MustCompile(`(^|/)[_.][^/]*/`)
	generated     = regexp.MustCompile(`^// Code generated .* DO NOT EDIT\.$`)
)

func silenced(file string, line int) Finding {
	return Finding{Rule: "bypass-suppression", Criterion: "T2", File: file, Line: line, Subject: "a finding is fixed, not silenced", Fix: "remove the suppression and fix what it hid"}
}

func bypasses(f File) []Finding {
	if f.Status == 'D' {
		return nil
	}
	if path.Ext(f.Path) != ".go" {
		return toolSuppressions(f)
	}
	var out []Finding
	if hidingDir.MatchString(f.Path) {
		out = append(out, Finding{
			Rule: "bypass-hidden-dir", Criterion: "T2", File: f.Path,
			Subject: "the go tool never builds, vets or tests a directory starting with _ or .", Fix: "move the code where it is checked",
		})
	}
	for _, l := range f.Added {
		out = append(out, lineBypasses(f.Path, l)...)
	}
	out = append(out, constraints(f)...)
	if isTestFile(f.Path) {
		out = append(out, testHooks(f)...)
	}
	return out
}

func lineBypasses(file string, l Line) []Finding {
	var out []Finding
	text := strings.TrimSpace(l.Text)
	add := func(rule, subject, fix string) {
		out = append(out, Finding{Rule: rule, Criterion: "T2", File: file, Line: l.N, Subject: subject, Fix: fix})
	}
	if suppression.MatchString(text) || shellSuppression.MatchString(text) {
		out = append(out, silenced(file, l.N))
	}
	if strings.HasPrefix(text, "//go:linkname") || strings.HasPrefix(text, "//go:debug") || text == `import "C"` {
		add("bypass-directive", "//go:linkname, //go:debug and cgo reach past the type system and the checks", "remove it")
	}
	if generated.MatchString(text) && !isGeneratedPath(file) {
		add("bypass-generated", "the generated-code header turns linters off", "only files under gen/ or named *_gen.go may carry it")
	}
	return out
}

func toolSuppressions(f File) []Finding {
	script := slices.Contains([]string{".ps1", ".psm1", ".psd1"}, strings.ToLower(path.Ext(f.Path)))
	var out []Finding
	for _, l := range f.Added {
		if shellSuppression.MatchString(l.Text) || script && psSuppression.MatchString(l.Text) {
			out = append(out, silenced(f.Path, l.N))
		}
	}
	return out
}

func isGeneratedPath(file string) bool {
	return strings.Contains("/"+file, "/gen/") || strings.HasSuffix(file, "_gen.go") || strings.HasSuffix(file, ".pb.go")
}
