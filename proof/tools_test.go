package proof_test

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	rscheck "github.com/McReaper/rumblestrip-go/internal/check"
	"github.com/McReaper/rumblestrip-go/internal/guard"
	rsfinding "github.com/McReaper/rumblestrip-go/internal/platform/finding"
)

// WHY: a case proves a rule only where an app runs what reports it: a gate
// of rumblestrip check, run as an app's CI runs it. Each tool's proof takes
// its findings from those gates, through their own flags, discovery and
// parsing, so a gate that breaks fails the tool's cases. gate is the gate's
// ID, less the system for a gate that runs once per target system; here
// says the proof can run it on this system.
type tool struct {
	prefix string
	gate   string
	read   reader
	here   bool
}

// WHY: a reader turns one of a gate's findings into a case's, or leaves it
// to the other tool that shares the gate.
type reader func(t *testing.T, prefix, line string) (finding, bool)

var tools = []tool{
	{golangciTool, "golangci-lint", ruleLast(linterRule), true},
	{vetTool, "rumblestrip-vet", ruleFirst, true},
	{archTool, "go-arch-lint", ruleFirst, true},
	{sweepTool, "sweep", ruleFirst, true},
	{"deadcode/", "deadcode", ruleNamed("unreachable"), true},
	{"nilaway/", "nilaway", ruleNamed("nil-panic"), true},
	{"gomod/", "dependencies", tidyChange, true},
	{"govulncheck/", "dependencies", vulnerability, true},
	{testTool, "go-test", ruleFirst, true},
	{"race/", "go-test", dataRace, raceRunner},
	{specTool, "spec", ruleFirst, true},
	{guardTool, "guard", ruleFirst, true},
	{"apidiff/", "guard", incompatible, true},
	{docsTool, "docs", ruleFirst, true},
	{"actionlint/", "actionlint", ruleLast(bracketRule), true},
	{"zizmor/", "zizmor", ruleFirst, true},
	{"shellcheck/", "shellcheck", ruleLast(bracketRule), true},
	{psTool, "psscriptanalyzer", ruleFirst, true},
	{"gitleaks/", "gitleaks", ruleFirst, true},
}

// WHY: these tools' cases have no proof of their own.
var standalone = []string{"actionlint/", "deadcode/", "gitleaks/", "gomod/", "govulncheck/", "nilaway/", "shellcheck/", "zizmor/"}

func TestStandaloneToolsFindNothingInTheCleanTrial(t *testing.T) {
	clean := changeOf(t)
	for _, prefix := range standalone {
		t.Run(strings.TrimSuffix(prefix, "/"), func(t *testing.T) {
			check(t, wantsOf(prefix), findingsOf(t, prefix, clean))
		})
	}
}

func TestStandaloneToolsReportEveryCase(t *testing.T) {
	for _, prefix := range standalone {
		t.Run(strings.TrimSuffix(prefix, "/"), func(t *testing.T) {
			proveTool(t, prefix)
		})
	}
}

func toolNamed(t *testing.T, prefix string) tool {
	t.Helper()
	i := slices.IndexFunc(tools, func(tl tool) bool { return tl.prefix == prefix })
	if i < 0 {
		t.Fatalf("no gate reports %s", prefix)
	}
	return tools[i]
}

// WHY: per-system gates find the same thing on each system; a case wants
// it once.
func findingsOf(t *testing.T, prefix, dir string) []finding {
	t.Helper()
	tl := toolNamed(t, prefix)
	var findings []finding
	for _, line := range gateFindings(t, dir, gatesNamed(t, tl.gate)) {
		if f, ok := tl.read(t, tl.prefix, line); ok && !slices.Contains(findings, f) {
			findings = append(findings, f)
		}
	}
	return findings
}

func proveTool(t *testing.T, prefix string) {
	t.Helper()
	proveCases(t, prefix, func(t *testing.T, dir string) []finding {
		t.Helper()
		return findingsOf(t, prefix, dir)
	})
}

// WHY: a gate that runs once per target system has an ID for each: the
// proof reads every system rumblestrip check builds for.
func gatesNamed(t *testing.T, name string) []string {
	t.Helper()
	var ids []string
	for _, g := range rscheck.Gates(rscheck.Options{}) {
		system, perSystem := strings.CutPrefix(g.ID, name+"-")
		if g.ID == name || perSystem && slices.Contains(guard.Systems(), system) {
			ids = append(ids, g.ID)
		}
	}
	if len(ids) == 0 {
		t.Fatalf("rumblestrip check has no gate %s", name)
	}
	return ids
}

// WHY: the proof runs the gates as an app's CI runs each one: on the
// change from its base, judged as a pull request, with the race detector
// where it runs. What waits for the owner's approval is still the gate's
// finding. A gate that couldn't run, or that the trial turned off, proves
// nothing.
func gateFindings(t *testing.T, dir string, gates []string) []string {
	t.Helper()
	withZizmor(t)
	results, err := rscheck.Run(t.Context(), rscheck.Options{Dir: dir, Base: "base", PullRequest: true, Race: raceRunner, Only: gates, VulnDB: vulnDB(t)})
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, r := range results {
		if r.Err != nil || r.Off != "" {
			t.Fatalf("%s did not run: %v%s", r.Gate, r.Err, r.Off)
		}
		lines = append(append(lines, logLines(slices.Concat(r.Findings, r.Notes))...), sizeNotes(r.Remarks)...)
	}
	return lines
}

// WHY: a remark fails nothing, yet a case wants the size's.
func sizeNotes(remarks []string) []string {
	return slices.DeleteFunc(slices.Clone(remarks), func(r string) bool { return !strings.Contains(r, ": size-") })
}

// WHY: a case wants a finding as the agent reads it, its line in the log.
func logLines(fs []rsfinding.Finding) []string {
	lines := make([]string, 0, len(fs))
	for _, f := range fs {
		lines = append(lines, f.String())
	}
	return lines
}

// WHY: the proof reads a snapshot of the vulnerability database, with the
// advisories m8-vulnerable-dep calls: a new advisory in the live one would
// change what the trial finds and redden every pull request. An app's gate
// reads the live one.
func vulnDB(t *testing.T) string {
	t.Helper()
	u, err := fileURL(filepath.Join("testdata", "vulndb"))
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func fileURL(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	p := filepath.ToSlash(abs)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String(), nil
}

// WHY: the dependencies gate reads the database it is given, here the
// snapshot, which holds what m8-vulnerable-dep calls, or one that holds
// nothing.
func TestTheDependenciesGateReadsTheDatabaseItIsGiven(t *testing.T) {
	dir := overlay(t, caseNamed(t, "m8-vulnerable-dep"))
	empty := t.TempDir()
	if err := os.Mkdir(filepath.Join(empty, "index"), 0o750); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"db.json": `{"modified":"2026-01-01T00:00:00Z"}`, "modules.json": "[]"} {
		if err := os.WriteFile(filepath.Join(empty, "index", name), []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	emptyDB, err := fileURL(empty)
	if err != nil {
		t.Fatal(err)
	}
	for db, want := range map[string]bool{vulnDB(t): true, emptyDB: false} {
		results, err := rscheck.Run(t.Context(), rscheck.Options{Dir: dir, Only: []string{"dependencies"}, VulnDB: db})
		if err != nil || len(results) != 1 || results[0].Err != nil {
			t.Fatalf("%s: %v %+v", db, err, results)
		}
		if got := strings.Contains(strings.Join(logLines(results[0].Findings), "\n"), "GO-2026-5970"); got != want {
			t.Errorf("with %s: GO-2026-5970 found %v, want %v: %q", db, got, want, results[0].Findings)
		}
	}
}

// WHY: a gate's finding says where first: a file and its line, and the
// column some tools add. golangci-lint and deadcode name the file with the
// system's separator; a case names it with slashes.
var findingAt = regexp.MustCompile(`^(.*?):(\d+)(?::\d+)?: (.*)$`)

func located(t *testing.T, line string) (finding, string, bool) {
	t.Helper()
	m := findingAt.FindStringSubmatch(line)
	if m == nil {
		return finding{}, "", false
	}
	return finding{file: filepath.ToSlash(m[1]), line: atoi(t, m[2])}, m[3], true
}

// WHY: a finding no reader understands is one no case can want: it fails
// the proof rather than vanish.
func unreadable(prefix, line string) finding {
	return finding{tool: prefix + "unreadable", text: line}
}

// WHY: Rumblestrip's own gates, and those whose tool it reads, name the
// rule first: "<file>:<line>: <rule>: <message>".
func ruleFirst(t *testing.T, prefix, line string) (finding, bool) {
	t.Helper()
	f, rest, ok := located(t, line)
	rule, msg, named := strings.Cut(rest, ": ")
	if !ok || !named {
		return unreadable(prefix, line), true
	}
	f.tool, f.text = prefix+rule, msg
	return f, true
}

var (
	bracketRule = regexp.MustCompile(` \[([A-Za-z0-9-]+)\]$`)
	linterRule  = regexp.MustCompile(` \(([a-z0-9-]+)\)$`)
)

// WHY: other tools name the rule last: actionlint and shellcheck in
// brackets, golangci-lint its linter in parentheses.
func ruleLast(rule *regexp.Regexp) reader {
	return func(t *testing.T, prefix, line string) (finding, bool) {
		t.Helper()
		f, rest, ok := located(t, line)
		m := rule.FindStringSubmatchIndex(rest)
		if !ok || m == nil {
			return unreadable(prefix, line), true
		}
		f.tool, f.text = prefix+rest[m[2]:m[3]], rest[:m[0]]
		return f, true
	}
}

// WHY: deadcode and nilaway find one kind of thing each, and name no rule.
func ruleNamed(rule string) reader {
	return func(t *testing.T, prefix, line string) (finding, bool) {
		t.Helper()
		f, rest, ok := located(t, line)
		if !ok {
			return unreadable(prefix, line), true
		}
		f.tool, f.text = prefix+rule, rest
		return f, true
	}
}

var vulnerabilityLine = regexp.MustCompile(`^Vulnerability #\d+: (\S+)$`)

// WHY: the dependencies gate reports what go mod tidy would change, and
// the vulnerabilities the code calls: each tool reads its own.
func tidyChange(t *testing.T, prefix, line string) (finding, bool) {
	t.Helper()
	if vulnerabilityLine.MatchString(line) {
		return finding{}, false
	}
	return ruleFirst(t, prefix, line)
}

// WHY: the gate names each vulnerability the code calls, not where it
// calls it: the finding is go.mod's, which requires the module.
func vulnerability(_ *testing.T, prefix, line string) (finding, bool) {
	m := vulnerabilityLine.FindStringSubmatch(line)
	if m == nil {
		return finding{}, false
	}
	return finding{tool: prefix + m[1], file: "go.mod", text: line}, true
}

// WHY: the guard runs apidiff, and reports each incompatible change to a
// library's API as the owner's to approve.
func incompatible(t *testing.T, prefix, line string) (finding, bool) {
	t.Helper()
	f, _ := ruleFirst(t, guardTool, line)
	if f.tool != guardTool+"protected-api" {
		return finding{}, false
	}
	f.tool = prefix + "incompatible"
	return f, true
}

var raceLine = regexp.MustCompile(`^([^\s:]+): (Test\S*): (race detected .*)$`)

// WHY: go test fails a test the race detector caught with a line of its
// own, in testing.go: the gate names the test's package, at no line.
func dataRace(_ *testing.T, prefix, line string) (finding, bool) {
	m := raceLine.FindStringSubmatch(line)
	if m == nil {
		return finding{}, false
	}
	return finding{tool: prefix + "data-race", file: m[1], text: m[3]}, true
}

// WHY: a place to run a tool: its directory, and the exit codes that mean
// it ran and found something.
type place struct {
	dir string
	ok  []int
}

// WHY: a tool that exits non-zero for findings is fine; one that couldn't
// run at all fails the proof rather than passing as "nothing found".
func runIn(t *testing.T, p place, argv ...string) []byte {
	t.Helper()
	dir, okCodes := p.dir, p.ok
	if len(argv) == 0 {
		t.Fatal("runIn: no command")
	}
	name, args := argv[0], argv[1:]
	cmd := exec.CommandContext(t.Context(), name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=readonly")
	out, err := cmd.Output()
	if err == nil {
		return out
	}
	if slices.Contains(okCodes, exitCode(err)) {
		return out
	}
	t.Fatalf("%s %v: %v\n%s%s", name, args, err, out, stderrOf(err))
	return nil
}
