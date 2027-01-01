package git

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Line is one line a patch adds: its number in the file after, and its
// text.
type Line struct {
	N    int
	Text string
}

// Patch is what a patch adds and removes in each file, by path: the path
// after, or the path before for a file it deletes.
type Patch struct {
	Added map[string][]Line
	Gone  map[string][]string
}

// Files returns every path p adds or removes a line in, sorted.
func (p Patch) Files() []string {
	files := append(slices.Collect(maps.Keys(p.Added)), slices.Collect(maps.Keys(p.Gone))...)
	slices.Sort(files)
	return slices.Compact(files)
}

// ChangeID names what a change does to one file: the lines it removes and
// those it adds, in order, whatever their numbers. A rebase that leaves the
// change as it was keeps its id.
func ChangeID(gone []string, added []Line) string {
	var b strings.Builder
	for _, l := range gone {
		b.WriteString("-" + l + "\n")
	}
	for _, l := range added {
		b.WriteString("+" + l.Text + "\n")
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// ParsePatch reads the patch Diff prints with --no-prefix, and refuses one
// it can't read whole.
//
// WHY: a hunk's header counts its lines, and only those are its own. An
// added line reading "++ x" is printed "+++ x": taken for a file's header,
// it would hand the lines after it to a file named x.
func ParsePatch(out string) (Patch, error) {
	r := patchReader{Patch: Patch{Added: map[string][]Line{}, Gone: map[string][]string{}}}
	for line := range strings.Lines(out) {
		if err := r.line(strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")); err != nil {
			return Patch{}, err
		}
	}
	if r.inHunk() {
		return Patch{}, fmt.Errorf("git diff: the patch ends inside a hunk of %s", r.file)
	}
	return r.Patch, nil
}

// WHY: a deleted file's lines are under its path before, which only its
// "--- " line names.
type patchReader struct {
	Patch
	before, file    string
	next            int
	toRemove, toAdd int
}

func (r *patchReader) inHunk() bool {
	return r.toRemove > 0 || r.toAdd > 0
}

func (r *patchReader) line(line string) error {
	if r.inHunk() {
		return r.hunkLine(line)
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
// for both sides, and "\ No newline at end of file" for neither. Any other
// line, or one past its side's count, means the patch isn't what it seems.
func (r *patchReader) hunkLine(line string) error {
	switch {
	case strings.HasPrefix(line, "+") && r.toAdd > 0:
		r.Added[r.file] = append(r.Added[r.file], Line{N: r.next, Text: line[1:]})
		r.next, r.toAdd = r.next+1, r.toAdd-1
	case strings.HasPrefix(line, "-") && r.toRemove > 0:
		r.Gone[r.file] = append(r.Gone[r.file], line[1:])
		r.toRemove--
	case (line == "" || strings.HasPrefix(line, " ")) && r.toRemove > 0 && r.toAdd > 0:
		r.next, r.toRemove, r.toAdd = r.next+1, r.toRemove-1, r.toAdd-1
	case !strings.HasPrefix(line, `\`):
		return fmt.Errorf("git diff: unexpected line %q in a hunk of %s", line, r.file)
	}
	return nil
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
