// Package loosened lists what a change to Rumblestrip loosens in what
// judges every app: a case removed, a want removed or loosened, a check
// turned off, and a change to the workflow that judges Rumblestrip
// (ADR 12).
package loosened

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/platform/git"
)

// CI is the workflow that judges every change to Rumblestrip and proves
// every rule.
const CI = ".github/workflows/ci.yml"

var wantFile = regexp.MustCompile(`^proof/cases/[^/]+/want\.txt$`)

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
	for _, p := range []string{f.Path, f.OldPath} {
		if what, ok := watched(p); ok {
			return []string{watchedChange(what, f)}, nil
		}
	}
	if f.Path == guard.GatesFile || f.OldPath == guard.GatesFile {
		return c.turnedOff(ctx), nil
	}
	was, now := cmp.Or(f.OldPath, f.Path), f.Path
	if !wantFile.MatchString(was) || f.Status == 'A' {
		return nil, nil
	}
	if !wantFile.MatchString(now) {
		now = was
	}
	return c.wants(ctx, was, now)
}

// WHY: the step runs the change's own lister, so a change to it, or to the
// proof's reader of the wants, could hide what it would list.
func watched(p string) (string, bool) {
	switch {
	case p == CI:
		return "The workflow that judges every change to Rumblestrip", true
	case strings.HasPrefix(p, "internal/loosened/") || p == "cmd/rumblestrip/loosened.go" || p == "proof/loosened_test.go":
		return "The code that lists what a change loosens", true
	case p == "proof/harness_test.go":
		return "The proof's reader of the cases' wants", true
	}
	return "", false
}

func watchedChange(what string, f guard.File) string {
	how := "changes: " + lines(len(f.Added)) + " added and " + lines(f.Removed) + " removed"
	switch {
	case f.Status == 'D':
		how = "is deleted"
	case f.OldPath != "" && f.OldPath != f.Path:
		how = "moves to " + guard.CodeSpan(f.Path)
	}
	return what + ", " + guard.CodeSpan(cmp.Or(f.OldPath, f.Path)) + ", " + how + "."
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

// WHY: a case git sees renamed is compared with what it was.
func (c change) wants(ctx context.Context, was, now string) ([]string, error) {
	before, err := git.Run(ctx, c.dir, "show", c.base+":"+was)
	if err != nil {
		return nil, err
	}
	after, err := readFile(c.dir, now)
	if errors.Is(err, fs.ErrNotExist) {
		return []string{"The case " + guard.CodeSpan(path.Base(path.Dir(was))) + " is removed, with every finding it wanted."}, nil
	}
	if err != nil {
		return nil, err
	}
	return compare(path.Base(path.Dir(now)), wantsIn(before), wantsIn(after)), nil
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
