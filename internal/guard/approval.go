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

// Edits is what an approved commit does to each file it changes: each
// path, from the repository's root, and the change's id (see
// git.ChangeID).
type Edits map[string]string

// Approval is what the owner approved on a change: its head, or earlier
// commits, each id with its edits. Dir is the module whose change they are
// compared with, and Base the branch it goes into.
type Approval struct {
	Dir   string
	Base  string
	Head  bool
	Edits map[string]Edits
}

// Covered returns the findings an approval is enough for. A finding is
// covered while the change does to its file what an approved commit did:
// the agent goes on without asking again, and a rebase that leaves the
// change as it was keeps the approval. Anything else done to the file
// reopens it: an edit after the approval, a conflict resolved the agent's
// way over a change the base made since, or a file put back as it was
// (#292).
// WHY: a power, a library's break and an MCP tool's change are read from
// the whole program, which a rebase changes: only an approval of HEAD
// covers them.
func Covered(ctx context.Context, fs []Finding, a Approval) ([]Finding, error) {
	if a.Head {
		return slices.DeleteFunc(slices.Clone(fs), func(f Finding) bool { return !NeedsApproval(f) }), nil
	}
	if len(a.Edits) == 0 {
		return nil, nil
	}
	h, err := readHead(ctx, a.Dir, a.Base)
	if err != nil {
		return nil, err
	}
	var out []Finding
	for _, f := range fs {
		if NeedsApproval(f) && f.File != "" && !readsTheProgram(f) && f.Rule != "protected-tools" && h.covers(f, a.Edits) {
			out = append(out, f)
		}
	}
	return out, nil
}

// WHY: a finding's path starts at its module's directory, the change's
// edits and the approved ones at the repository's root.
type head struct {
	edits  Edits
	prefix string
}

func readHead(ctx context.Context, dir, base string) (head, error) {
	prefix, err := git.Run(ctx, dir, "rev-parse", "--show-prefix")
	if err != nil {
		return head{}, fmt.Errorf("read the change: %w", err)
	}
	d, err := Read(ctx, dir, base)
	if err != nil {
		return head{}, fmt.Errorf("read the change: %w", err)
	}
	edits := Edits{}
	for _, f := range d.Files {
		edits[f.Path] = git.ChangeID(f.Gone, f.Added)
	}
	return head{edits, strings.TrimSuffix(prefix, "\n")}, nil
}

// WHY: a file an approved commit leaves as its base had it is in none of
// its edits, so that approval covers no change to it.
func (h head) covers(f Finding, approved map[string]Edits) bool {
	file := h.prefix + f.File
	for _, e := range approved {
		if id, ok := e[file]; ok && id == h.edits[file] {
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

// ReadEdits reads the approved edits in dir, by commit: one file per
// approved commit, named by its id, each line a change id, a space and a
// path. No dir, or one that doesn't exist, holds none.
func ReadEdits(dir string) (edits map[string]Edits, err error) {
	edits = map[string]Edits{}
	if dir == "" {
		return edits, nil
	}
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return edits, nil
	}
	if err != nil {
		return nil, fmt.Errorf("approved edits: %w", err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, fmt.Errorf("approved edits: %w", err)
	}
	for _, e := range entries {
		data, err := root.ReadFile(e.Name())
		if err != nil {
			return nil, fmt.Errorf("approved edits %s: %w", e.Name(), err)
		}
		t, err := ParseEdits(string(data))
		if err != nil {
			return nil, fmt.Errorf("approved edits %s: %w", e.Name(), err)
		}
		edits[e.Name()] = t
	}
	return edits, nil
}

// ParseEdits reads one approved commit's edits: each line a change id, a
// space and a path.
func ParseEdits(text string) (Edits, error) {
	e := Edits{}
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		id, path, ok := strings.Cut(sc.Text(), " ")
		if !ok || id == "" || path == "" {
			return nil, fmt.Errorf("%q is not a change id and a path", sc.Text())
		}
		e[path] = id
	}
	return e, sc.Err()
}
