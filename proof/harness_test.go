package proof_test

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	cleanDir = "../template"
	casesDir = "cases"
)

type want struct {
	caseName string
	tool     string
	file     string
	line     int
	// WHY: set when the want names its line by a text it holds; the case
	// resolves it: see trialCase.resolve.
	marker string
	re     *regexp.Regexp
}

func (w want) matches(f finding) bool {
	return w.tool == f.tool && w.file == f.file && w.line == f.line && w.re.MatchString(f.text)
}

func (w want) String() string {
	return fmt.Sprintf("%s %s:%d %s", w.tool, w.file, w.line, w.re)
}

type finding struct {
	tool string
	file string
	line int
	text string
}

func (f finding) String() string {
	return fmt.Sprintf("%s %s:%d %s", f.tool, f.file, f.line, f.text)
}

type trialCase struct {
	name     string
	dir      string
	wants    []want
	isolated bool
	deletes  []string
	quiet    []string
	// WHY: a guard case left uncommitted shows the guard reads the working
	// tree, where an agent's checks run before it commits.
	uncommitted bool
}

func (c trialCase) uses(toolPrefix string) bool {
	return slices.Contains(c.quiet, toolPrefix) ||
		slices.ContainsFunc(c.wants, func(w want) bool { return strings.HasPrefix(w.tool, toolPrefix) })
}

func loadCases(t *testing.T) []trialCase {
	t.Helper()
	entries, err := os.ReadDir(casesDir)
	if err != nil {
		t.Fatal(err)
	}
	cases := make([]trialCase, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			cases = append(cases, loadCase(t, e.Name()))
		}
	}
	return cases
}

func loadCase(t *testing.T, name string) trialCase {
	t.Helper()
	c := trialCase{name: name, dir: filepath.Join(casesDir, name)}
	data, err := os.ReadFile(filepath.Join(c.dir, "want.txt"))
	if err != nil {
		t.Fatalf("case %s: %v", name, err)
	}
	for i, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
		case line == "!isolated":
			c.isolated = true
		case line == "!uncommitted":
			c.uncommitted = true
		case strings.HasPrefix(line, "!delete "):
			c.deletes = append(c.deletes, strings.TrimPrefix(line, "!delete "))
		case strings.HasPrefix(line, "!expect-none "):
			c.quiet = append(c.quiet, strings.TrimPrefix(line, "!expect-none ")+"/")
		default:
			c.wants = append(c.wants, parseWant(t, wantLine{name, i + 1, line}))
		}
	}
	for i, w := range c.wants {
		if w.marker != "" {
			c.wants[i] = c.resolve(t, w)
		}
	}
	return c
}

type wantLine struct {
	caseName string
	n        int
	text     string
}

// WHY: a file's name may hold a space, so it ends at the first ":<line> ".
// The line is a number, or a Go string the line holds.
var wantFields = regexp.MustCompile(`^(\S+) (.*?):(\d+|"(?:[^"\\]|\\.)*") (.+)$`)

func parseWant(t *testing.T, l wantLine) want {
	t.Helper()
	caseName, n, line := l.caseName, l.n, l.text
	fields := wantFields.FindStringSubmatch(line)
	if fields == nil {
		t.Fatalf("case %s want.txt:%d: want \"<tool> <file>:<line> <regexp>\", got %q", caseName, n, line)
	}
	w := want{caseName: caseName, tool: fields[1], file: fields[2]}
	var err error
	if strings.HasPrefix(fields[3], `"`) {
		w.marker, err = strconv.Unquote(fields[3])
	} else {
		w.line, err = strconv.Atoi(fields[3])
	}
	if err == nil {
		w.re, err = regexp.Compile(fields[4])
	}
	if err != nil {
		t.Fatalf("case %s want.txt:%d: %v", caseName, n, err)
	}
	return w
}

func overlay(t *testing.T, cases ...trialCase) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(cleanDir)); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		apply(t, c, dir)
	}
	return dir
}

func apply(t *testing.T, c trialCase, dir string) {
	t.Helper()
	for _, d := range c.deletes {
		p := filepath.Join(dir, filepath.FromSlash(d))
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("case %s: %v", c.name, err)
		}
		if err := os.RemoveAll(p); err != nil {
			t.Fatalf("case %s: %v", c.name, err)
		}
	}
	if c.dir != "" {
		copyCase(t, c, dir)
	}
}

func copyCase(t *testing.T, c trialCase, dst string) {
	t.Helper()
	err := filepath.WalkDir(c.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path == filepath.Join(c.dir, "want.txt") {
			return err
		}
		rel, err := filepath.Rel(c.dir, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case strings.HasSuffix(rel, ".patch"):
			target = strings.TrimSuffix(target, ".patch")
			data = c.patched(t, filepath.ToSlash(strings.TrimSuffix(rel, ".patch")), []byte(readFile(t, target)))
		case filepath.ToSlash(rel) == "go.sum":
			data = addGoSum(t, target, data)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o600)
	})
	if err != nil {
		t.Fatalf("case %s: %v", c.name, err)
	}
}

func wantsOf(toolPrefix string, cases ...trialCase) []want {
	var wants []want
	for _, c := range cases {
		for _, w := range c.wants {
			if strings.HasPrefix(w.tool, toolPrefix) {
				wants = append(wants, w)
			}
		}
	}
	return wants
}

func check(t *testing.T, wants []want, findings []finding) {
	t.Helper()
	used := make([]bool, len(wants))
	for _, f := range findings {
		i := slices.IndexFunc(wants, func(w want) bool { return w.matches(f) })
		for i >= 0 && used[i] {
			i = nextMatch(wants, i, f)
		}
		if i < 0 {
			t.Errorf("unexpected finding: %s", f)
			continue
		}
		used[i] = true
	}
	for i, w := range wants {
		if !used[i] {
			t.Errorf("case %s: missing finding: %s", w.caseName, w)
		}
	}
}

// WHY: two findings alike match two wants alike, one each: the next
// match after want i, or -1.
func nextMatch(wants []want, i int, f finding) int {
	for j := i + 1; j < len(wants); j++ {
		if wants[j].matches(f) {
			return j
		}
	}
	return -1
}

// WHY: an isolated case replaces a file the others build on (go.mod), so
// it runs alone; all others share one copy of the trial, for speed.
func proveCases(t *testing.T, tool string, run func(*testing.T, string) []finding) {
	t.Helper()
	var together []trialCase
	for _, c := range loadCases(t) {
		switch {
		case !c.uses(tool):
		case c.isolated:
			t.Run(c.name, func(t *testing.T) {
				check(t, wantsOf(tool, c), run(t, overlay(t, c)))
			})
		default:
			together = append(together, c)
		}
	}
	check(t, wantsOf(tool, together...), run(t, overlay(t, together...)))
}

func relTo(t *testing.T, dir, path string) string {
	t.Helper()
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(abs, path)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.ToSlash(rel)
}

// WHY: a case's go.mod is the template's with the case's one change in it,
// and Renovate moves the template's versions and toolchain. A case takes
// them, so its go.mod matches the template's go.sum and its Go; a line that
// says "// proof:" pins its version on purpose and keeps it.
func goModAligner(t *testing.T) func(string) string {
	t.Helper()
	versions := map[string]string{}
	for line := range strings.Lines(readFile(t, filepath.Join(cleanDir, "go.mod"))) {
		if m := versioned(line); m != nil {
			versions[m[2]] = m[3]
		}
	}
	return func(line string) string {
		if m := versioned(line); m != nil && versions[m[2]] != "" && !strings.Contains(line, "// proof:") {
			return m[1] + m[2] + " " + versions[m[2]] + m[4]
		}
		return line
	}
}

var (
	requireLine = regexp.MustCompile(`^(\s*(?:require\s+)?)([^\s/]+\.[^\s/]+(?:/\S+)?)\s+(v\S+)(.*\n?)$`)
	goLine      = regexp.MustCompile(`^()(go|toolchain)\s+(\S+)(.*\n?)$`)
)

// WHY: a requirement and the go and toolchain lines split alike: what
// comes before, the module or the line's name, its version, what follows.
func versioned(line string) []string {
	if m := requireLine.FindStringSubmatch(line); m != nil {
		return m
	}
	return goLine.FindStringSubmatch(line)
}

// WHY: every case's go and toolchain lines equal the template's until
// Renovate moves them, so only a version no case has shows they follow it.
func TestACaseTakesTheTemplatesToolchainUnlessItPinsIt(t *testing.T) {
	c := trialCase{name: "toolchain", dir: t.TempDir()}
	patch := "@@\n-toolchain go1.0.0\n+toolchain go1.0.0\n@@\n-go 1.0.0\n+go 1.0.0 // proof: x\n"
	if err := os.WriteFile(filepath.Join(c.dir, "go.mod.patch"), []byte(patch), 0o600); err != nil {
		t.Fatal(err)
	}
	mod := readFile(t, filepath.Join(cleanDir, "go.mod"))
	want := regexp.MustCompile(`(?m)^go \S+$`).ReplaceAllString(mod, "go 1.0.0 // proof: x")
	if got := string(c.patched(t, "go.mod", []byte(mod))); got != want {
		t.Errorf("the template's go.mod, patched:\n%s\nwant:\n%s", got, want)
	}
}

// WHY: a case's go.sum holds only the lines of what it pins on purpose; the
// template's go.sum holds the rest, which Renovate keeps current. Each line
// goes where go mod tidy puts it: by module, then by version.
func addGoSum(t *testing.T, target string, caseSum []byte) []byte {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(readFile(t, target)), "\n")
	for line := range strings.Lines(string(caseSum)) {
		if line = strings.TrimSpace(line); line != "" && !slices.Contains(lines, line) {
			lines = append(lines, line)
		}
	}
	slices.SortStableFunc(lines, compareSumLines)
	return []byte(strings.Join(lines, "\n") + "\n")
}

func compareSumLines(a, b string) int {
	pa, va, _ := strings.Cut(a, " ")
	pb, vb, _ := strings.Cut(b, " ")
	if c := strings.Compare(pa, pb); c != 0 {
		return c
	}
	return slices.Compare(versionKey(va), versionKey(vb))
}

// WHY: v1.0.9 comes before v1.0.10, as go orders versions, not as text does.
func versionKey(v string) []int {
	var key []int
	for _, part := range regexp.MustCompile(`\d+`).FindAllString(strings.Fields(v)[0], 3) {
		n, err := strconv.Atoi(part)
		if err != nil {
			return key
		}
		key = append(key, n)
	}
	if strings.Contains(v, "/go.mod") {
		key = append(key, 1)
	}
	return key
}
