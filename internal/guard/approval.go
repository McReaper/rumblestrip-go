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

// Tree is an approved commit's files: each path, from the repository's
// root, and its git blob id.
type Tree map[string]string

// Approval is what the owner approved on a change: its head, or earlier
// commits, each id with its files. Dir is the module whose HEAD they are
// compared with, and Base the branch the change goes into.
type Approval struct {
	Dir   string
	Base  string
	Head  bool
	Trees map[string]Tree
}

// Covered returns the findings an approval is enough for. A finding is
// covered while its file is, at HEAD, as in an approved commit: the agent
// goes on without asking again, and touching the file reopens the
// approval. A power or a library's break is read from the whole program,
// and covered by what an approved commit's sheet said (see head.reread).
// An MCP tool's change is covered by an approval of HEAD alone.
//
// WHY: a tool comes from all the code and any file it embeds, and the
// sheet words its change the same way whatever its new schema: only the
// commit the owner approved shows the tool they read.
func Covered(ctx context.Context, fs []Finding, a Approval) ([]Finding, error) {
	if a.Head {
		return slices.DeleteFunc(slices.Clone(fs), func(f Finding) bool { return !f.NeedsApproval() }), nil
	}
	if len(a.Trees) == 0 {
		return nil, nil
	}
	h, err := readHead(ctx, a.Dir)
	if err != nil {
		return nil, err
	}
	var out, again []Finding
	for _, f := range fs {
		if !f.NeedsApproval() || f.File == "" || f.Rule == "protected-tools" {
			continue
		}
		if readsTheProgram(f) {
			again = append(again, f)
		} else if h.covers(f, a.Trees) {
			out = append(out, f)
		}
	}
	more, err := h.reread(ctx, again, a)
	return append(out, more...), err
}

// WHY: a finding's path starts at its module's directory, HEAD's files and
// the approved trees at the repository's root.
type head struct {
	files  Tree
	prefix string
}

// WHY: the approved trees, from GitHub's API, start at the repository's
// root and hold each path as it is. --full-tree and -z do the same, where
// git would start at the working directory and quote an unusual letter.
func readHead(ctx context.Context, dir string) (head, error) {
	prefix, err := git.Run(ctx, dir, "rev-parse", "--show-prefix")
	if err != nil {
		return head{}, fmt.Errorf("read HEAD's files: %w", err)
	}
	out, err := git.Run(ctx, dir, "ls-tree", "-r", "-z", "--full-tree", "HEAD")
	if err != nil {
		return head{}, fmt.Errorf("read HEAD's files: %w", err)
	}
	files := Tree{}
	for entry := range strings.SplitSeq(out, "\x00") {
		meta, p, _ := strings.Cut(entry, "\t")
		if fields := strings.Fields(meta); len(fields) == 3 && fields[1] == "blob" {
			files[p] = fields[2]
		}
	}
	return head{files, strings.TrimSuffix(prefix, "\n")}, nil
}

// WHY: an empty id stands for a file a tree doesn't have, so an approved
// deletion stays approved while the file stays deleted.
func (h head) covers(f Finding, trees map[string]Tree) bool {
	file := h.prefix + f.File
	for _, t := range trees {
		if t[file] == h.files[file] {
			return true
		}
	}
	return false
}

// WHY: the approved commits whose program is HEAD's, file for file.
func (h head) sameProgram(trees map[string]Tree) []string {
	now := h.files.only(isProgram)
	var ids []string
	for id, t := range trees {
		if maps.Equal(t.only(isProgram), now) {
			ids = append(ids, id)
		}
	}
	return ids
}

// WHY: capslock follows calls, and the values they pass, across packages
// and into libraries, and an API holds types from other packages: another
// file, another package or a library's update can give a package a power
// or break a library while its own files stay as approved.
func readsTheProgram(f Finding) bool {
	return f.Rule == "protected-capability" || f.Rule == "protected-api"
}

func isProgram(p string) bool {
	switch path.Base(p) {
	case "go.mod", "go.sum", "go.work", "go.work.sum":
		return true
	}
	return path.Ext(p) == ".go" && !isTestFile(p)
}

func (t Tree) only(in func(string) bool) Tree {
	out := Tree{}
	for p, id := range t {
		if in(p) {
			out[p] = id
		}
	}
	return out
}

// ReadTrees reads the approved trees in dir, by commit: one file per
// approved commit, named by its id, each line a blob id, a space and a
// path. No dir, or one that doesn't exist, holds none.
func ReadTrees(dir string) (trees map[string]Tree, err error) {
	trees = map[string]Tree{}
	if dir == "" {
		return trees, nil
	}
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return trees, nil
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
		trees[e.Name()] = t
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
