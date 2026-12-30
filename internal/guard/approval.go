package guard

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/git"
)

// Tree is an approved commit's files: each path, from the repository's
// root, and its git blob id.
type Tree map[string]string

// Approval is what the owner approved on a change: its head, or earlier
// commits, each id with its files. Dir is the module whose HEAD they are
// compared with.
type Approval struct {
	Dir   string
	Head  bool
	Trees map[string]Tree
}

// Covered returns the findings an approval is enough for. A finding is
// covered while its file is, at HEAD, as in an approved commit: the agent
// goes on without asking again, and touching the file reopens the
// approval.
// WHY: a power, a library's break and an MCP tool's change are read from
// the whole program, which a rebase changes: only an approval of HEAD
// covers them.
func Covered(ctx context.Context, fs []Finding, a Approval) ([]Finding, error) {
	if a.Head {
		return slices.DeleteFunc(slices.Clone(fs), func(f Finding) bool { return !NeedsApproval(f) }), nil
	}
	if len(a.Trees) == 0 {
		return nil, nil
	}
	h, err := readHead(ctx, a.Dir)
	if err != nil {
		return nil, err
	}
	var out []Finding
	for _, f := range fs {
		if NeedsApproval(f) && f.File != "" && !readsTheProgram(f) && f.Rule != "protected-tools" && h.covers(f, a.Trees) {
			out = append(out, f)
		}
	}
	return out, nil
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

// WHY: capslock follows calls, and the values they pass, across packages
// and into libraries, and an API holds types from other packages: another
// file, another package or a library's update can give a package a power
// or break a library while its own files stay as approved.
func readsTheProgram(f Finding) bool {
	return f.Rule == "protected-capability" || f.Rule == "protected-api"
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
