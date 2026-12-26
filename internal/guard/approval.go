package guard

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/git"
)

// Tree is an approved commit's files: each path's git blob id.
type Tree map[string]string

// Approval is what a code owner approved on a change: its head, or earlier
// commits whose trees hold the protected files they saw. Dir is the
// repository whose HEAD the trees are compared with.
type Approval struct {
	Dir   string
	Head  bool
	Trees []Tree
}

// Covered returns the findings an approval is enough for. A finding is
// covered while the files it is read from are, at HEAD, as in an approved
// tree: the agent goes on without asking again, and touching them reopens
// the approval. A change over the size needs the head approved: more code
// is more to read.
func Covered(ctx context.Context, fs []Finding, a Approval) ([]Finding, error) {
	var head Tree
	if !a.Head && len(a.Trees) > 0 {
		var err error
		if head, err = headTree(ctx, a.Dir); err != nil {
			return nil, err
		}
	}
	var out []Finding
	for _, f := range fs {
		if covers(f, a, head) {
			out = append(out, f)
		}
	}
	return out, nil
}

func covers(f Finding, a Approval, head Tree) bool {
	switch {
	case !f.NeedsApproval():
		return false
	case a.Head:
		return true
	case f.File == "" || strings.HasPrefix(f.Rule, "size-"):
		return false
	}
	from := readFrom(f)
	now := head.only(from)
	return slices.ContainsFunc(a.Trees, func(t Tree) bool { return maps.Equal(t.only(from), now) })
}

// WHY: the trees hold files, not findings, and the same files give the
// same finding. Most are read from their file, a library's API from its
// package's files. A power is one line a package, at one call (ADR 10),
// and capslock follows calls and the values they pass across packages and
// into libraries: another file, another package or a library's update can
// give a package a power while the call stays as approved.
func readFrom(f Finding) func(string) bool {
	switch f.Rule {
	case "protected-api":
		return func(p string) bool { return path.Dir(p) == f.File && isBuilt(p) }
	case "protected-capability":
		return func(p string) bool {
			return path.Base(p) == "go.mod" || path.Base(p) == "go.sum" || isBuilt(p)
		}
	}
	return func(p string) bool { return p == f.File }
}

// WHY: generated code is built into the program too, so it counts here,
// unlike in the size.
func isBuilt(p string) bool {
	return path.Ext(p) == ".go" && !isTestFile(p)
}

// WHY: a path absent from both trees matches, so an approved deletion stays
// approved while the file stays deleted.
func (t Tree) only(in func(string) bool) Tree {
	out := Tree{}
	for p, id := range t {
		if in(p) {
			out[p] = id
		}
	}
	return out
}

// WHY: -z keeps each path as it is: git quotes one with an unusual letter,
// and the approved trees, from GitHub's API, never do.
func headTree(ctx context.Context, dir string) (Tree, error) {
	out, err := git.Run(ctx, dir, "ls-tree", "-r", "-z", "HEAD")
	if err != nil {
		return nil, fmt.Errorf("read HEAD's files: %w", err)
	}
	t := Tree{}
	for entry := range strings.SplitSeq(out, "\x00") {
		meta, p, _ := strings.Cut(entry, "\t")
		if fields := strings.Fields(meta); len(fields) == 3 && fields[1] == "blob" {
			t[p] = fields[2]
		}
	}
	return t, nil
}

// ReadTrees reads the approved trees in dir, one file per approved commit,
// each line a blob id, a space and a path. No dir, or one that doesn't
// exist, holds none.
func ReadTrees(dir string) (trees []Tree, err error) {
	if dir == "" {
		return nil, nil
	}
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("approved trees: %w", err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, fmt.Errorf("approved trees: %w", err)
	}
	for _, e := range entries {
		data, err := root.ReadFile(e.Name())
		if err != nil {
			return nil, fmt.Errorf("approved tree %s: %w", e.Name(), err)
		}
		t, err := ParseTree(string(data))
		if err != nil {
			return nil, fmt.Errorf("approved tree %s: %w", e.Name(), err)
		}
		trees = append(trees, t)
	}
	return trees, nil
}

// ParseTree reads one approved tree: each line a blob id, a space and a path.
func ParseTree(text string) (Tree, error) {
	t := Tree{}
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		id, path, ok := strings.Cut(sc.Text(), " ")
		if !ok || id == "" || path == "" {
			return nil, fmt.Errorf("%q is not a blob id and a path", sc.Text())
		}
		t[path] = id
	}
	return t, sc.Err()
}
