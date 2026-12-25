// Package mutesting runs go-mutesting and reads the report it writes.
package mutesting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// Mutant is one mutation: where it starts, the mutator, the first line it
// wrote (empty when it only removed code), and whether a test killed it.
type Mutant struct {
	File    string
	Line    int
	Mutator string
	Wrote   string
	Killed  bool
	// DropsErrorReturn: the mutant only removes the return of an
	// `if err != nil` block, or of the nil check right after it on a value
	// the same call returned.
	DropsErrorReturn bool
}

// Run mutates the packages in dir, given as ./dir patterns, and returns the
// mutants. go-mutesting writes each mutant over the source while the tests
// run: dir must be a copy.
//
// WHY: go-mutesting exits 1 when a mutant lived; any other failure means it
// did not run, which must not pass as a perfect score.
func Run(ctx context.Context, dir string, pkgs []string) ([]Mutant, error) {
	out, err := run.Command(ctx, dir, append([]string{"go-mutesting"}, pkgs...)...)
	if err != nil {
		return nil, err
	}
	if out.Code > 1 {
		return nil, fmt.Errorf("go-mutesting: exit %d: %s", out.Code, strings.TrimSpace(string(out.Stderr)))
	}
	return Read(dir)
}

type entry struct {
	Mutator struct {
		Name string `json:"mutatorName"`
		File string `json:"originalFilePath"`
		Line int    `json:"originalStartLine"`
	} `json:"mutator"`
	Diff string `json:"diff"`
}

type report struct {
	Escaped  []entry `json:"escaped"`
	Killed   []entry `json:"killed"`
	TimedOut []entry `json:"timeouted"`
}

// Read reads the report.json go-mutesting wrote in dir: a timed out mutant
// counts as killed.
func Read(dir string) (ms []Mutant, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", dir, err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	data, err := root.ReadFile("report.json")
	if err != nil {
		return nil, fmt.Errorf("read go-mutesting's report: %w", err)
	}
	var r report
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("decode go-mutesting's report: %w", err)
	}
	src := sources{root: root, files: map[string][]string{}}
	for _, e := range r.Escaped {
		ms = append(ms, e.mutant(false, src))
	}
	for _, e := range slices.Concat(r.Killed, r.TimedOut) {
		ms = append(ms, e.mutant(true, src))
	}
	return ms, nil
}

func (e entry) mutant(killed bool, src sources) Mutant {
	m := e.Mutator
	removed, guard, ok := removedReturn(m.Name, e.Diff)
	drops := ok && returnsErr.MatchString(removed) && ifErr.MatchString(guard)
	return Mutant{
		File: filepath.ToSlash(m.File), Line: m.Line, Mutator: m.Name, Wrote: wrote(e.Diff), Killed: killed,
		DropsErrorReturn: drops || ok && nilAfterError(src.lines(m.File), m.Line, guard),
	}
}

// WHY: the source tells what the diff's few lines of context may not: the
// error's check above a nil check.
type sources struct {
	root  *os.Root
	files map[string][]string
}

func (s sources) lines(file string) []string {
	if l, ok := s.files[file]; ok {
		return l
	}
	data, err := s.root.ReadFile(filepath.FromSlash(file))
	if err != nil {
		data = nil
	}
	s.files[file] = strings.Split(string(data), "\n")
	return s.files[file]
}

var (
	returnsErr = regexp.MustCompile(`^\s*return\b.*\berr\)?$`)
	ifErr      = regexp.MustCompile(`\berr != nil \{\s*$`)
	returnLine = regexp.MustCompile(`^\s*return\b`)
	nilCheck   = regexp.MustCompile(`^\s*if (\w+) == nil \{\s*$`)
	closing    = regexp.MustCompile(`^\s*\}\s*$`)
)

// WHY: go-mutesting's branch mutators replace a block's body and show the
// removed lines in a diff; one removed return is that block whole, and the
// line above it is the block's test.
func removedReturn(mutator, diff string) (removed, guard string, ok bool) {
	if !strings.HasPrefix(mutator, "branch/") {
		return "", "", false
	}
	lines := strings.Split(diff, "\n")
	at := -1
	for i, l := range lines {
		if !strings.HasPrefix(l, "-") || strings.HasPrefix(l, "---") {
			continue
		}
		if at >= 0 {
			return "", "", false
		}
		at = i
	}
	if at <= 0 || !returnLine.MatchString(lines[at][1:]) {
		return "", "", false
	}
	return lines[at][1:], lines[at-1], true
}

// WHY: nilaway can't see that a call answers whenever its error is nil, so
// it asks for a check of the answer right after the error's (#128). No test
// can make the call answer nil without an error: like the error's return,
// that check's return is left out (ADR 4). It counts only right after
// `x, err := call` and its one-return `if err != nil` block.
func nilAfterError(src []string, line int, guard string) bool {
	m := nilCheck.FindStringSubmatch(guard)
	if m == nil || line < 2 || line > len(src) || strings.TrimSpace(src[line-1]) != strings.TrimSpace(guard) {
		return false
	}
	i := above(src, line-1)
	for _, want := range []*regexp.Regexp{closing, returnsErr, ifErr} {
		if i < 0 || !want.MatchString(src[i]) {
			return false
		}
		i = above(src, i)
	}
	return i >= 0 && regexp.MustCompile(`\b`+m[1]+`, err :?= `).MatchString(src[i])
}

// WHY: a comment or a blank line may sit between the checks.
func above(src []string, i int) int {
	for i--; i >= 0; i-- {
		if t := strings.TrimSpace(src[i]); t != "" && !strings.HasPrefix(t, "//") {
			return i
		}
	}
	return -1
}

func wrote(diff string) string {
	for l := range strings.Lines(diff) {
		if strings.HasPrefix(l, "+") && !strings.HasPrefix(l, "+++") {
			return strings.TrimSpace(l[1:])
		}
	}
	return ""
}
