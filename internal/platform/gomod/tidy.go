package gomod

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// Change is a line go mod tidy changes in go.mod or go.sum. A removed line
// is Line of the current file. An added line goes below Line, or at the
// top when Line is 0.
type Change struct {
	File  string
	Line  int
	Added bool
	Text  string
}

// Tidy returns what go mod tidy would change in the module at dir: nothing
// when go.mod and go.sum are tidy.
//
// WHY: go mod tidy -diff exits 1 and prints its diff when they aren't.
// Exit 1 with nothing printed is an error, such as a go.mod it can't parse.
func Tidy(ctx context.Context, dir string) ([]Change, error) {
	out, err := run.Command(ctx, dir, "go", "mod", "tidy", "-diff")
	switch {
	case err != nil:
		return nil, err
	case out.Code == 0:
		return nil, nil
	case out.Code != 1 || len(bytes.TrimSpace(out.Stdout)) == 0:
		return nil, fmt.Errorf("go mod tidy -diff: exit %d: %s", out.Code, strings.TrimSpace(string(out.Stderr)))
	}
	changes, err := changesOf(string(out.Stdout))
	if err == nil && len(changes) == 0 {
		err = fmt.Errorf("go mod tidy -diff: a diff with no line Rumblestrip can read:\n%s", out.Stdout)
	}
	return changes, err
}

var hunkStart = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+`)

func changesOf(diff string) ([]Change, error) {
	var d diffReader
	for l := range strings.Lines(diff) {
		if err := d.read(strings.TrimRight(l, "\r\n")); err != nil {
			return nil, err
		}
	}
	return d.changes, nil
}

// WHY: the diff is unified, one file after the other, each named
// current/<file>. Reading it line by line, the reader keeps the file and
// the current file's next line.
type diffReader struct {
	file    string
	next    int
	changes []Change
}

func (d *diffReader) read(l string) error {
	name, isFile := strings.CutPrefix(l, "--- current/")
	hunk := hunkStart.FindStringSubmatch(l)
	switch {
	case isFile:
		d.file = name
	case hunk != nil:
		return d.startHunk(hunk[1], hunk[2])
	case d.file != "" && l != "" && !strings.HasPrefix(l, "+++ "):
		d.change(l[0], strings.TrimSpace(l[1:]))
	}
	return nil
}

// WHY: a hunk's start is its first line of the current file, or with no
// line of it, the line it follows.
func (d *diffReader) startHunk(start, count string) error {
	n, err := strconv.Atoi(start)
	if err != nil {
		return fmt.Errorf("go mod tidy -diff: a hunk at line %q: %w", start, err)
	}
	d.next = n
	if count == "0" {
		d.next++
	}
	return nil
}

func (d *diffReader) change(kind byte, text string) {
	switch kind {
	case ' ':
		d.next++
	case '-':
		d.changes = append(d.changes, Change{File: d.file, Line: d.next, Text: text})
		d.next++
	case '+':
		d.changes = append(d.changes, Change{File: d.file, Line: d.next - 1, Added: true, Text: text})
	}
}
