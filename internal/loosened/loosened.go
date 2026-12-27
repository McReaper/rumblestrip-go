// Package loosened lists what a change to Rumblestrip loosens in what
// judges every app: a case removed, a want removed or loosened, a check
// turned off, and a change to the workflow that judges Rumblestrip
// (ADR 12).
package loosened

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/platform/git"
)

// CI is the workflow that judges every change to Rumblestrip and proves
// every rule.
const CI = ".github/workflows/ci.yml"

var wantFile = regexp.MustCompile(`^proof/cases/([^/]+)/want\.txt$`)

// List returns, in plain words, what the change from base's merge base to
// the working tree of the repository whose top is dir loosens, in the
// order of the files it touches.
//
// WHY: nothing fails on what it lists. Rumblestrip's own refactors move
// and rewrite wants, so a failure would block them: the owner reads the
// list before merging.
func List(ctx context.Context, dir, base string) ([]string, error) {
	d, err := guard.Read(ctx, dir, base)
	if err != nil {
		return nil, err
	}
	c := change{dir: dir, base: d.Base}
	var out []string
	for _, f := range d.Files {
		items, err := c.of(ctx, f)
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
	}
	return out, nil
}

// WHY: what the change loosens is read from the merge base to the working
// tree, as the guard reads the change.
type change struct {
	dir, base string
}

func (c change) of(ctx context.Context, f guard.File) ([]string, error) {
	switch {
	case f.Path == CI || f.OldPath == CI:
		return []string{ciChange(f)}, nil
	case f.Path == guard.GatesFile || f.OldPath == guard.GatesFile:
		return c.turnedOff(ctx), nil
	}
	was := f.Path
	if f.OldPath != "" {
		was = f.OldPath
	}
	m := wantFile.FindStringSubmatch(was)
	if m == nil || f.Status == 'A' {
		return nil, nil
	}
	return c.wants(ctx, m[1])
}

func ciChange(f guard.File) string {
	what := "changes: " + lines(len(f.Added)) + " added and " + lines(f.Removed) + " removed"
	switch {
	case f.Status == 'D':
		what = "is deleted"
	case f.Path != CI:
		what = "moves to " + guard.CodeSpan(f.Path)
	}
	return "The workflow that judges every change to Rumblestrip, " + guard.CodeSpan(CI) + ", " + what + "."
}

func lines(n int) string {
	if n == 1 {
		return "1 line"
	}
	return fmt.Sprintf("%d lines", n)
}

// WHY: a check the change turns back on, or keeps off for a new reason,
// judges no less.
func (c change) turnedOff(ctx context.Context) []string {
	before, err := guard.GatesAt(ctx, c.dir, c.base)
	var after map[string]string
	if err == nil {
		after, err = guard.GatesIn(c.dir)
	}
	if err != nil {
		return []string{guard.CodeSpan(guard.GatesFile) + " changes, and which checks it turns off can't be read: " + guard.CodeSpan(err.Error()) + "."}
	}
	var out []string
	for _, id := range slices.Sorted(maps.Keys(after)) {
		if _, was := before[id]; !was {
			out = append(out, "The "+guard.CodeSpan(id)+" check turns off, because "+guard.CodeSpan(after[id])+".")
		}
	}
	return out
}

func (c change) wants(ctx context.Context, name string) ([]string, error) {
	p := "proof/cases/" + name + "/want.txt"
	before, err := git.Run(ctx, c.dir, "show", c.base+":"+p)
	if err != nil {
		return nil, err
	}
	after, err := readFile(c.dir, p)
	if errors.Is(err, fs.ErrNotExist) {
		return []string{"The case " + guard.CodeSpan(name) + " is removed, with every finding it wanted."}, nil
	}
	if err != nil {
		return nil, err
	}
	return compare(name, wantsIn(before), wantsIn(after)), nil
}

func readFile(dir, p string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", fmt.Errorf("open %s: %w", dir, err)
	}
	data, err := root.ReadFile(filepath.FromSlash(p))
	if err = errors.Join(err, root.Close()); err != nil {
		return "", fmt.Errorf("read %s: %w", p, err)
	}
	return string(data), nil
}
