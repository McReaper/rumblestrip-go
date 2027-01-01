package guard

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/git"
)

// Edits is what a commit does to each file it changes, against its merge
// base: each path, from the repository's root, and the change's id (see
// git.ChangeID).
type Edits map[string]string

// Approval is what the owner approved on a change: its head, or earlier
// commits, by their ids. Dir is the module whose change they are compared
// with, and Base the branch it goes into.
type Approval struct {
	Dir     string
	Base    string
	Head    bool
	Commits []string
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
	if len(a.Commits) == 0 {
		return nil, nil
	}
	h, err := readHead(ctx, a)
	if err != nil {
		return nil, err
	}
	approved, err := h.approved(ctx, a)
	if err != nil {
		return nil, err
	}
	var out []Finding
	for _, f := range fs {
		if NeedsApproval(f) && f.File != "" && !readsTheProgram(f) && f.Rule != "protected-tools" && h.covers(f, approved) {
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

func readHead(ctx context.Context, a Approval) (head, error) {
	prefix, err := git.Run(ctx, a.Dir, "rev-parse", "--show-prefix")
	if err != nil {
		return head{}, fmt.Errorf("read the change: %w", err)
	}
	edits, err := editsOf(ctx, a, "HEAD")
	return head{edits, strings.TrimSuffix(prefix, "\n")}, err
}

// WHY: an approved commit a rebase left behind is fetched by its id, and
// git may not have it: one it lacks approves nothing.
func (h head) approved(ctx context.Context, a Approval) ([]Edits, error) {
	var out []Edits
	for _, c := range a.Commits {
		if !commitID.MatchString(c) {
			return nil, fmt.Errorf("approved commit %q names no commit", c)
		}
		if _, err := git.Run(ctx, a.Dir, "cat-file", "-e", c+"^{commit}"); err != nil {
			continue
		}
		e, err := editsOf(ctx, a, c)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// WHY: what commit does to each file, against its merge base with the
// branch the change goes into, as the same git diff reads it for HEAD and
// for an approved commit.
func editsOf(ctx context.Context, a Approval, commit string) (Edits, error) {
	if err := git.CheckRef(a.Base); err != nil {
		return nil, fmt.Errorf("read what %s changes: %w", commit, err)
	}
	mb, err := git.Run(ctx, a.Dir, "merge-base", a.Base, commit)
	if err != nil {
		return nil, fmt.Errorf("read what %s changes: %w", commit, err)
	}
	out, err := git.Diff(ctx, a.Dir, "-U0", "--no-prefix", "-M", strings.TrimSpace(mb), commit)
	if err != nil {
		return nil, fmt.Errorf("read what %s changes: %w", commit, err)
	}
	p, err := git.ParsePatch(out)
	if err != nil {
		return nil, err
	}
	edits := Edits{}
	for _, f := range p.Files() {
		edits[f] = git.ChangeID(p.Gone[f], p.Added[f])
	}
	return edits, nil
}

// WHY: a file an approved commit leaves as its base had it is in none of
// its edits, so that approval covers no change to it.
func (h head) covers(f Finding, approved []Edits) bool {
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

// WHY: a commit is named by its hash alone, which git can't take for an
// option.
var commitID = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// ReadCommits reads the commits the owner approved, one id a line, from
// file. No file, or one that doesn't exist, holds none.
func ReadCommits(file string) (_ []string, err error) {
	if file == "" {
		return nil, nil
	}
	root, err := os.OpenRoot(filepath.Dir(file))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("approved commits: %w", err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	data, err := root.ReadFile(filepath.Base(file))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("approved commits: %w", err)
	}
	return strings.Fields(string(data)), nil
}
