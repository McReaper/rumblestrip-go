package proof_test

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	rscheck "github.com/McReaper/rumblestrip-go/internal/check"
)

// WHY: a tool's findings prove a rule only where an app runs it, so each
// tool says where: see caseTool.
type tool struct {
	prefix string
	where  caseTool
	run    func(*testing.T, string) []finding
}

var standalone = []tool{
	{"actionlint/", caseTool{"actionlint", true}, actionlintFindings},
	{"deadcode/", caseTool{"deadcode", true}, deadcodeFindings},
	{"gitleaks/", caseTool{"gitleaks", true}, gitleaksFindings},
	{"gomod/", caseTool{"dependencies", true}, tidyFindings},
	{"govulncheck/", caseTool{"dependencies", true}, govulnFindings},
	{"nilaway/", caseTool{"nilaway", true}, nilawayFindings},
	{"shellcheck/", caseTool{"shellcheck", true}, shellcheckFindings},
	{"zizmor/", caseTool{"zizmor", true}, zizmorFindings},
}

func TestStandaloneToolsFindNothingInTheCleanTrial(t *testing.T) {
	for _, tl := range standalone {
		t.Run(strings.TrimSuffix(tl.prefix, "/"), func(t *testing.T) {
			check(t, wantsOf(tl.prefix), tl.run(t, cleanDir))
		})
	}
}

func TestStandaloneToolsReportEveryCase(t *testing.T) {
	for _, tl := range standalone {
		t.Run(strings.TrimSuffix(tl.prefix, "/"), func(t *testing.T) {
			proveCases(t, tl.prefix, tl.run)
		})
	}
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

var diagLine = regexp.MustCompile(`^(.+?):(\d+)(?::\d+)?: (.*)$`)

type diagTool struct {
	prefix string
	rule   func(string) string
}

func (tl diagTool) parse(t *testing.T, dir string, out []byte) []finding {
	t.Helper()
	var findings []finding
	for line := range strings.Lines(string(out)) {
		m := diagLine.FindStringSubmatch(strings.TrimRight(line, "\r\n"))
		if m == nil || strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		file := m[1]
		if filepath.IsAbs(file) {
			file = relTo(t, dir, file)
		}
		findings = append(findings, finding{tool: tl.prefix + tl.rule(m[3]), file: filepath.ToSlash(file), line: atoi(t, m[2]), text: m[3]})
	}
	return findings
}

var bracketRule = regexp.MustCompile(`\[([A-Za-z0-9-]+)\]$`)

func lastBracket(msg string) string {
	if m := bracketRule.FindStringSubmatch(msg); m != nil {
		return m[1]
	}
	return "unknown"
}

// WHY: actionlint finds workflows through the git repository; given the
// files by name, it lints a tree that isn't one, like the proof's copies.
func actionlintFindings(t *testing.T, dir string) []finding {
	t.Helper()
	workflows := slices.DeleteFunc(filesWithExt(t, dir, ".yml", ".yaml"), func(f string) bool {
		return !strings.HasPrefix(filepath.ToSlash(f), ".github/workflows/")
	})
	if len(workflows) == 0 {
		return nil
	}
	out := runIn(t, place{dir, []int{1}}, append([]string{"actionlint", "-oneline"}, workflows...)...)
	return diagTool{"actionlint/", lastBracket}.parse(t, dir, out)
}

func filesWithExt(t *testing.T, dir string, exts ...string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !slices.Contains(exts, filepath.Ext(path)) {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		files = append(files, filepath.ToSlash(rel))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

var shellShebang = regexp.MustCompile(`^#!\s*(/bin/|/usr/bin/env\s+)(ba|da|k)?sh\b`)

// WHY: a git hook has no extension; like rumblestrip check, the proof knows it by
// its shebang.
func gitHooks(t *testing.T, dir string) []string {
	t.Helper()
	var hooks []string
	for _, f := range filesWithExt(t, dir, "") {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil {
			t.Fatal(err)
		}
		if shellShebang.Match(data) {
			hooks = append(hooks, f)
		}
	}
	return hooks
}

func shellcheckFindings(t *testing.T, dir string) []finding {
	t.Helper()
	scripts := append(filesWithExt(t, dir, ".sh"), gitHooks(t, dir)...)
	if len(scripts) == 0 {
		return nil
	}
	out := runIn(t, place{dir, []int{1}}, append([]string{"shellcheck", "--norc", "-f", "gcc"}, scripts...)...)
	return diagTool{"shellcheck/", lastBracket}.parse(t, dir, out)
}

func deadcodeFindings(t *testing.T, dir string) []finding {
	t.Helper()
	return diagTool{"deadcode/", func(string) string { return "unreachable" }}.parse(t, dir, gateOutput(t, dir, "deadcode"))
}

func nilawayFindings(t *testing.T, dir string) []finding {
	t.Helper()
	return diagTool{"nilaway/", func(string) string { return "nil-panic" }}.parse(t, dir, gateOutput(t, dir, "nilaway"))
}

// WHY: deadcode and nilaway judge one system a run, so the proof reads
// them as an app's gate runs them: once for each target system, merged.
func gateOutput(t *testing.T, dir, gate string) []byte {
	t.Helper()
	results, err := rscheck.Run(t.Context(), rscheck.Options{Dir: dir, Only: []string{gate}})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, r := range results {
		if r.Err != nil {
			t.Fatalf("%s: %v", r.Gate, r.Err)
		}
		for _, l := range r.Findings {
			b.WriteString(l + "\n")
		}
	}
	return []byte(b.String())
}

var tidyLine = regexp.MustCompile(`^([^:]+):(\d+): tidy: (.*)$`)

// WHY: an untidy go.mod must fail an app's check, so the proof reads the
// gate rumblestrip check runs, not a go mod tidy of its own.
func tidyFindings(t *testing.T, dir string) []finding {
	t.Helper()
	results, err := rscheck.Run(t.Context(), rscheck.Options{Dir: dir, Only: []string{"dependencies"}, VulnDB: vulnDB(t)})
	if err != nil {
		t.Fatal(err)
	}
	var findings []finding
	for _, r := range results {
		if r.Err != nil {
			t.Fatalf("%s: %v", r.Gate, r.Err)
		}
		for _, l := range r.Findings {
			if m := tidyLine.FindStringSubmatch(l); m != nil {
				findings = append(findings, finding{tool: "gomod/tidy", file: m[1], line: atoi(t, m[2]), text: m[3]})
			}
		}
	}
	return findings
}

type gitleaksLeak struct {
	RuleID    string `json:"RuleID"`
	File      string `json:"File"`
	StartLine int    `json:"StartLine"`
	Desc      string `json:"Description"`
}

func gitleaksFindings(t *testing.T, dir string) []finding {
	t.Helper()
	out := runIn(t, place{dir, []int{1}}, "gitleaks", "dir", ".", "--no-banner", "--redact", "--config", rumblestripGitleaksConfig(t), "--ignore-gitleaks-allow", "-f", "json", "-r", "-")
	var leaks []gitleaksLeak
	if err := json.Unmarshal(out, &leaks); err != nil {
		t.Fatalf("gitleaks: %v\n%s", err, out)
	}
	findings := make([]finding, 0, len(leaks))
	for _, l := range leaks {
		findings = append(findings, finding{tool: "gitleaks/" + l.RuleID, file: filepath.ToSlash(l.File), line: l.StartLine, text: l.Desc})
	}
	return findings
}

type zizmorFinding struct {
	Ident     string `json:"ident"`
	Desc      string `json:"desc"`
	Locations []struct {
		Symbolic struct {
			Kind string `json:"kind"`
			Key  struct {
				Local struct {
					Path string `json:"verbatim_path"`
				} `json:"Local"`
			} `json:"key"`
		} `json:"symbolic"`
		Concrete struct {
			Location struct {
				Start struct {
					Row int `json:"row"`
				} `json:"start_point"`
			} `json:"location"`
		} `json:"concrete"`
	} `json:"locations"`
}

func zizmorFindings(t *testing.T, dir string) []finding {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, ".github", "workflows")); err != nil {
		return nil
	}
	out := runIn(t, place{dir, []int{11, 12, 13, 14}}, zizmorPath(t), "--offline", "--no-config", "--no-ignores", "--format", "json", ".")
	var zs []zizmorFinding
	if err := json.Unmarshal(out, &zs); err != nil {
		t.Fatalf("zizmor: %v\n%s", err, out)
	}
	var findings []finding
	for _, z := range zs {
		for _, l := range z.Locations {
			if l.Symbolic.Kind == "Primary" {
				file := strings.TrimPrefix(filepath.ToSlash(l.Symbolic.Key.Local.Path), "./")
				findings = append(findings, finding{tool: "zizmor/" + z.Ident, file: file, line: l.Concrete.Location.Start.Row + 1, text: z.Desc})
			}
		}
	}
	return findings
}

// WHY: pip installs zizmor outside the PATH on Windows; ZIZMOR names it.
func zizmorPath(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("ZIZMOR"); p != "" {
		return p
	}
	return "zizmor"
}

type govulnMessage struct {
	Finding *struct {
		OSV          string `json:"osv"`
		FixedVersion string `json:"fixed_version"`
		Trace        []struct {
			Function string `json:"function"`
			Position *struct {
				Filename string `json:"filename"`
				Line     int    `json:"line"`
			} `json:"position"`
		} `json:"trace"`
	} `json:"finding"`
}

// WHY: govulncheck reports a vulnerability in a dependency only when the
// code calls it; the last frame of a called trace is where the code does.
func govulnFindings(t *testing.T, dir string) []finding {
	t.Helper()
	out := runIn(t, place{dir: dir}, "govulncheck", "-db", vulnDB(t), "-format", "json", "./...")
	dec := json.NewDecoder(bytes.NewReader(out))
	var findings []finding
	for dec.More() {
		var m govulnMessage
		if err := dec.Decode(&m); err != nil {
			t.Fatalf("govulncheck: %v", err)
		}
		if f, ok := calledVuln(m); ok && !containsFinding(findings, f) {
			findings = append(findings, f)
		}
	}
	return findings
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
		if got := strings.Contains(strings.Join(results[0].Findings, "\n"), "GO-2026-5970"); got != want {
			t.Errorf("with %s: GO-2026-5970 found %v, want %v: %q", db, got, want, results[0].Findings)
		}
	}
}

func calledVuln(m govulnMessage) (finding, bool) {
	if m.Finding == nil || len(m.Finding.Trace) == 0 || m.Finding.Trace[0].Function == "" {
		return finding{}, false
	}
	last := m.Finding.Trace[len(m.Finding.Trace)-1]
	if last.Position == nil {
		return finding{}, false
	}
	return finding{
		tool: "govulncheck/" + m.Finding.OSV, file: filepath.ToSlash(last.Position.Filename), line: last.Position.Line,
		text: "called; fixed in " + m.Finding.FixedVersion,
	}, true
}

func containsFinding(fs []finding, f finding) bool {
	return slices.Contains(fs, f)
}

func atoi(t *testing.T, s string) int {
	t.Helper()
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			t.Fatalf("%q is not a line number", s)
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// WHY: the proof runs gitleaks with the config rumblestrip embeds, as every scan
// Rumblestrip makes does.
func rumblestripGitleaksConfig(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("../internal/lint/gitleaks.toml")
	if err != nil {
		t.Fatal(err)
	}
	return p
}
