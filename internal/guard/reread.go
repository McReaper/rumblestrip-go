package guard

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"

	"github.com/McReaper/rumblestrip-go/internal/platform/capslock"
)

// WHY: a commit's id is what git archive reads, and a name that starts
// with - would be read as an option.
var commitID = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// WHY: once the program moves, a power or a library's break is read again
// at each approved commit. What the owner read is the sheet's line: the
// powers a package gains, or a break. HEAD's stay approved while they are
// among those an approved commit had, whatever else the code did since. A
// commit git can't find, or whose program can't be read, leaves them to
// the files, which no longer match.
func reread(ctx context.Context, fs []Finding, a Approval) (out []Finding, err error) {
	if len(fs) == 0 || a.Base == "" {
		return nil, nil
	}
	module, err := output(ctx, a.Dir, "go", "list", "-m")
	if err != nil {
		return nil, err
	}
	mergeBase, err := output(ctx, a.Dir, "git", "merge-base", a.Base, "HEAD")
	if err != nil {
		return nil, err
	}
	scratch, err := os.MkdirTemp("", "rumblestrip-approved-*")
	if err != nil {
		return nil, fmt.Errorf("make the approved commits' directory: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(scratch)) }()
	r := rereader{dir: a.Dir, module: module, scratch: scratch, base: mergeBase}
	for _, f := range fs {
		r.powers = r.powers || f.Rule == "protected-capability"
		if f.Rule == "protected-api" && !slices.Contains(r.libraries, f.File) {
			r.libraries = append(r.libraries, f.File)
		}
	}
	return r.reread(ctx, fs, a)
}

// WHY: each tree is read in a directory of its own, under scratch, and for
// what waits only: its packages' powers, and the breaks of each library.
// base is the merge base HEAD's findings were read against, as Run reads
// them.
type rereader struct {
	dir, module, scratch, base string
	powers                     bool
	libraries                  []string
}

// WHY: what an approved commit had is what its sheet said: each package's
// powers, and its libraries' breaks.
type approvedAt struct {
	powers map[[2]string]bool
	breaks []Finding
}

func (r rereader) reread(ctx context.Context, fs []Finding, a Approval) ([]Finding, error) {
	base, err := r.extract(ctx, r.base)
	if err != nil {
		return nil, err
	}
	var commits []approvedAt
	for id := range a.Trees {
		if c, ok := r.commit(ctx, id, base); ok {
			commits = append(commits, c)
		}
	}
	if len(commits) == 0 {
		return nil, nil
	}
	before, after, err := r.powersNow(ctx, base)
	if err != nil {
		return nil, err
	}
	var out []Finding
	for _, f := range fs {
		gained := gainedAt(before, after, f)
		if slices.ContainsFunc(commits, func(c approvedAt) bool { return c.covers(f, gained) }) {
			out = append(out, f)
		}
	}
	return out, nil
}

func (r rereader) extract(ctx context.Context, rev string) (string, error) {
	dir, err := os.MkdirTemp(r.scratch, "tree-*")
	if err != nil {
		return "", fmt.Errorf("make a directory for %s: %w", rev, err)
	}
	return dir, trees{head: r.dir, base: dir, module: r.module}.extractBase(ctx, rev)
}

// WHY: a commit git can't find, or whose program doesn't build, covers
// nothing: a rebase can leave a commit behind, and the CI fetches it.
func (r rereader) commit(ctx context.Context, id, base string) (approvedAt, bool) {
	if !commitID.MatchString(id) {
		return approvedAt{}, false
	}
	dir, err := r.extract(ctx, id)
	if err != nil {
		return approvedAt{}, false
	}
	c := approvedAt{}
	if c.powers, err = r.powersAt(ctx, dir); err != nil {
		return approvedAt{}, false
	}
	t := trees{head: dir, base: base, module: r.module}
	for _, p := range r.libraries {
		breaks, err := t.packageAPI(ctx, p)
		if err != nil {
			return approvedAt{}, false
		}
		c.breaks = append(c.breaks, breaks...)
	}
	return c, true
}

func (r rereader) powersAt(ctx context.Context, dir string) (map[[2]string]bool, error) {
	has := map[[2]string]bool{}
	if !r.powers {
		return has, nil
	}
	caps, err := capslock.Own(ctx, dir, r.module)
	for _, c := range caps {
		has[[2]string{c.Dir, c.Name}] = true
	}
	return has, err
}

// WHY: what a package gains is what it has at HEAD and lacked at the base,
// as the sheet reads it. A program capslock can't read gains nothing it
// can tell, and its powers are left to the files.
func (r rereader) powersNow(ctx context.Context, base string) (before, after []capslock.Capability, err error) {
	if !r.powers {
		return nil, nil, nil
	}
	if before, err = capslock.Own(ctx, base, r.module); err == nil {
		after, err = capslock.Own(ctx, r.dir, r.module)
	}
	if _, ok := errors.AsType[*capslock.Unreadable](err); ok {
		return nil, nil, nil
	}
	return before, after, err
}

// WHY: a power's finding stands at a call of the package that gains it, so
// the package is the one HEAD's powers place at that call.
func gainedAt(before, after []capslock.Capability, f Finding) [][2]string {
	if f.Rule != "protected-capability" {
		return nil
	}
	i := slices.IndexFunc(after, func(c capslock.Capability) bool { return c.File == f.File && c.Line == f.Line })
	if i < 0 {
		return nil
	}
	had := map[[2]string]bool{}
	for _, c := range before {
		had[[2]string{c.Dir, c.Name}] = true
	}
	var out [][2]string
	for _, c := range after {
		if k := [2]string{c.Dir, c.Name}; c.Dir == after[i].Dir && !had[k] {
			out = append(out, k)
		}
	}
	return out
}

func (c approvedAt) covers(f Finding, gained [][2]string) bool {
	if f.Rule == "protected-api" {
		return slices.Contains(c.breaks, f)
	}
	return len(gained) > 0 && !slices.ContainsFunc(gained, func(k [2]string) bool { return !c.powers[k] })
}
