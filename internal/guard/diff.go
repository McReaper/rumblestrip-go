// Package guard checks a change against the rules no linter can see: what
// it adds that hides code from the checks, which protected files it
// touches, and how big it is (criteria T2 and T3).
package guard

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/git"
)

// Line is one added line: its number in the new file and its text.
type Line struct {
	N    int
	Text string
}

// File is one file the change touches.
type File struct {
	Path    string
	OldPath string // the path before a rename, else empty
	Status  byte   // 'A' added, 'M' modified, 'D' deleted, 'R' renamed
	Added   []Line
	Removed int
	Gone    []string // the removed lines' text
}

// Diff is a change: every file it touches, and the commit it starts from.
type Diff struct {
	Files []File
	Base  string // base's merge base with HEAD, set by Read
}

// AddedLines returns the numbers of the lines d adds to each file keep
// takes, by path, deleted files left out.
func (d Diff) AddedLines(keep func(path string) bool) map[string][]int {
	out := map[string][]int{}
	for _, f := range d.Files {
		if f.Status == 'D' || !keep(f.Path) {
			continue
		}
		for _, l := range f.Added {
			out[f.Path] = append(out[f.Path], l.N)
		}
	}
	return out
}

// IsProductionGo reports whether p is a Go file the program is built
// from: neither a test nor under testdata.
func IsProductionGo(p string) bool {
	return strings.HasSuffix(p, ".go") && !isTestFile(p)
}

// Read returns the change from base's merge base to the working tree of
// the git repository at dir: commits, staged and unstaged edits, and new
// files git doesn't track yet.
//
// WHY: an agent runs the checks before it commits; a guard that read
// commits only passed work it never saw.
func Read(ctx context.Context, dir, base string) (Diff, error) {
	if err := git.CheckRef(base); err != nil {
		return Diff{}, fmt.Errorf("base: %w", err)
	}
	mb, err := git.Run(ctx, dir, "merge-base", base, "HEAD")
	if err != nil {
		return Diff{}, err
	}
	d, err := readTracked(ctx, dir, strings.TrimSpace(mb))
	if err != nil {
		return Diff{}, err
	}
	untracked, err := readUntracked(ctx, dir)
	if err != nil {
		return Diff{}, err
	}
	d.Files = append(d.Files, untracked...)
	d.Base = strings.TrimSpace(mb)
	return d, nil
}

func readTracked(ctx context.Context, dir, from string) (Diff, error) {
	status, err := git.Diff(ctx, dir, "--name-status", "-z", "-M", from)
	if err != nil {
		return Diff{}, err
	}
	patch, err := git.Diff(ctx, dir, "-U0", "--no-prefix", "-M", from)
	if err != nil {
		return Diff{}, err
	}
	return Parse(status, patch)
}

func readUntracked(ctx context.Context, dir string) (files []File, err error) {
	out, err := git.Run(ctx, dir, "ls-files", "-z", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", dir, err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	for p := range strings.SplitSeq(strings.TrimSuffix(out, "\x00"), "\x00") {
		if p == "" {
			continue
		}
		data, err := root.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", p, err)
		}
		files = append(files, File{Path: p, Status: 'A', Added: linesOf(string(data))})
	}
	return files, nil
}

func linesOf(text string) []Line {
	var out []Line
	for l := range strings.Lines(text) {
		out = append(out, Line{N: len(out) + 1, Text: strings.TrimRight(l, "\r\n")})
	}
	return out
}

// Parse builds a Diff from the output of git diff --name-status -z and
// -U0 --no-prefix, both with -M, as git.Diff runs them.
func Parse(status, patch string) (Diff, error) {
	files, err := parseStatus(status)
	if err != nil {
		return Diff{}, err
	}
	p, err := parsePatch(patch)
	if err != nil {
		return Diff{}, err
	}
	for i := range files {
		files[i].Added = p.added[files[i].Path]
		files[i].Gone = p.gone[files[i].Path]
		files[i].Removed = len(files[i].Gone)
	}
	return Diff{Files: files}, nil
}

// WHY: with -z, git gives each name as it is, whatever it holds: a status,
// then the path, or for a rename or a copy the path before and after.
func parseStatus(out string) ([]File, error) {
	if out == "" {
		return nil, nil
	}
	fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	var files []File
	for len(fields) > 0 {
		f, n, err := statusEntry(fields)
		if err != nil {
			return nil, err
		}
		files, fields = append(files, f), fields[n:]
	}
	return files, nil
}

func statusEntry(fields []string) (File, int, error) {
	status := fields[0]
	paths := 1
	if strings.HasPrefix(status, "R") || strings.HasPrefix(status, "C") {
		paths = 2
	}
	if status == "" || len(fields) <= paths {
		return File{}, 0, fmt.Errorf("git diff --name-status: status %q names no path", status)
	}
	f := File{Status: status[0], Path: fields[paths]}
	if f.Status == 'R' {
		f.OldPath = fields[1]
	}
	return f, paths + 1, nil
}

// WHY: a deleted file's lines are under its path before, which only its
// "--- " line names.
type patchReader struct {
	added           map[string][]Line
	gone            map[string][]string
	before, file    string
	next            int
	toRemove, toAdd int
}

// WHY: a hunk's header counts its lines, and only those are its own. An
// added line reading "++ x" is printed "+++ x": taken for a file's
// header, it would hand the lines after it to a file named x.
func parsePatch(out string) (patchReader, error) {
	r := patchReader{added: map[string][]Line{}, gone: map[string][]string{}}
	for line := range strings.Lines(out) {
		if err := r.line(strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")); err != nil {
			return patchReader{}, err
		}
	}
	return r, nil
}

func (r *patchReader) line(line string) error {
	if r.toRemove > 0 || r.toAdd > 0 {
		r.hunkLine(line)
		return nil
	}
	switch {
	case strings.HasPrefix(line, "--- "):
		r.before = headerPath(line[len("--- "):])
	case strings.HasPrefix(line, "+++ "):
		r.file = headerPath(line[len("+++ "):])
		if r.file == "/dev/null" {
			r.file = r.before
		}
	case strings.HasPrefix(line, "@@ "):
		return r.hunk(line)
	}
	return nil
}

// WHY: GIT_DIFF_OPTS can add context lines despite -U0, and
// diff.suppressBlankEmpty prints a blank one empty. A context line counts
// for both sides, and "\ No newline at end of file" for neither.
func (r *patchReader) hunkLine(line string) {
	switch {
	case strings.HasPrefix(line, "+"):
		r.added[r.file] = append(r.added[r.file], Line{N: r.next, Text: line[1:]})
		r.next++
		r.toAdd--
	case strings.HasPrefix(line, "-"):
		r.gone[r.file] = append(r.gone[r.file], line[1:])
		r.toRemove--
	case line == "" || strings.HasPrefix(line, " "):
		r.next++
		r.toRemove--
		r.toAdd--
	}
}

var hunkHeader = regexp.MustCompile(`^@@ -\d+(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

func (r *patchReader) hunk(header string) error {
	m := hunkHeader.FindStringSubmatch(header)
	if m == nil {
		return fmt.Errorf("git diff: unexpected hunk header %q", header)
	}
	removed, errRemoved := hunkLength(m[1])
	start, errStart := strconv.Atoi(m[2])
	added, errAdded := hunkLength(m[3])
	if err := errors.Join(errRemoved, errStart, errAdded); err != nil {
		return fmt.Errorf("git diff: hunk header %q: %w", header, err)
	}
	r.next, r.toRemove, r.toAdd = start, removed, added
	return nil
}

// WHY: a hunk's header leaves out a length of one.
func hunkLength(field string) (int, error) {
	if field == "" {
		return 1, nil
	}
	return strconv.Atoi(field)
}

// WHY: git ends a name holding a space with a tab, and quotes C-style one
// holding a control character, a quote or a backslash, even with
// core.quotePath off.
func headerPath(label string) string {
	label = strings.TrimSuffix(label, "\t")
	quoted, ok := strings.CutPrefix(label, `"`)
	if !ok {
		return label
	}
	quoted = strings.TrimSuffix(quoted, `"`)
	var b strings.Builder
	for len(quoted) > 0 {
		c, n := unescape(quoted)
		b.WriteByte(c)
		quoted = quoted[n:]
	}
	return b.String()
}

// WHY: git escapes \a, \b, \t, \n, \v, \f, \r, \" and \\ by name, and any
// other byte it quotes as three octal digits.
func unescape(s string) (byte, int) {
	const names, values = `abtnvfr"\`, "\a\b\t\n\v\f\r\"\\"
	if s[0] != '\\' || len(s) == 1 {
		return s[0], 1
	}
	if i := strings.IndexByte(names, s[1]); i >= 0 {
		return values[i], 2
	}
	n, err := strconv.ParseUint(s[1:min(4, len(s))], 8, 8)
	if err != nil || len(s) < 4 {
		return s[1], 2
	}
	return byte(n), 4
}
