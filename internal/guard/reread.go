package guard

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"

	"github.com/McReaper/rumblestrip-go/internal/platform/capslock"
)

// WHY: a commit's id is what git reads, and a name that starts with -
// would be read as an option.
var commitID = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// WHY: each approved commit costs capslock runs, and the newest is the
// likeliest to cover HEAD.
const maxApprovedCommits = 3

// WHY: a power or a library's break is read from the whole program and
// the base it is compared with. What the owner read is the approved
// commit's sheet: the powers each package gained against the commit's own
// base, and the breaks it had there. HEAD's stay approved while they are
// among them, whatever else the code did since. A commit git can't find,
// or a change with no branch to go into, has a base this can't tell, and
// the files decide. A commit's base is its merge base with the branch the
// change goes into now: a stacked pull request retargeted since was judged
// against another, which this can't know.
func (h head) reread(ctx context.Context, fs []Finding, a Approval) (out []Finding, err error) {
	same := h.sameProgram(a.Trees)
	if len(fs) == 0 || a.Base == "" {
		if len(same) == 0 {
			return nil, nil
		}
		return fs, nil
	}
	r, err := newRereader(ctx, fs, a)
	if err != nil {
		return nil, err
	}
	if r.scratch, err = os.MkdirTemp("", "rumblestrip-approved-*"); err != nil {
		return nil, fmt.Errorf("make the approved commits' directory: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(r.scratch)) }()
	base, err := r.mergeBase(ctx, "HEAD")
	if err != nil {
		return nil, err
	}
	if r.sameBase(ctx, same, base) {
		return fs, nil
	}
	return r.reread(ctx, fs, r.newest(ctx, a.Trees))
}

func newRereader(ctx context.Context, fs []Finding, a Approval) (rereader, error) {
	module, err := output(ctx, a.Dir, "go", "list", "-m")
	if err != nil {
		return rereader{}, err
	}
	r := rereader{
		dir: a.Dir, branch: a.Base, module: module,
		trees: map[string]string{}, caps: map[string][]capslock.Capability{},
	}
	for _, f := range fs {
		r.powers = r.powers || f.Rule == "protected-capability"
		if f.Rule == "protected-api" && !slices.Contains(r.libraries, f.File) {
			r.libraries = append(r.libraries, f.File)
		}
	}
	return r, nil
}

// WHY: the same program against the same base gives the same findings, so
// no tool runs. A commit git can't find has a base this can't tell, and
// its files decide.
func (r rereader) sameBase(ctx context.Context, ids []string, head string) bool {
	for _, id := range ids {
		if !commitID.MatchString(id) {
			return true
		}
		if base, err := r.mergeBase(ctx, id); err != nil || base == head {
			return true
		}
	}
	return false
}

// WHY: each tree is extracted once, under scratch, and read for what waits
// only: its packages' powers, and the breaks of each library. trees maps a
// revision to its directory, and caps a directory to its powers.
type rereader struct {
	dir, branch, module, scratch string
	powers                       bool
	libraries                    []string
	trees                        map[string]string
	caps                         map[string][]capslock.Capability
}

// WHY: what a commit's sheet said: the powers each package gained against
// the commit's base, and its libraries' breaks.
type sheetAt struct {
	gained map[[2]string]bool
	breaks []Finding
}

func (r rereader) reread(ctx context.Context, fs []Finding, ids []string) ([]Finding, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	now, err := r.now(ctx)
	if err != nil {
		return nil, err
	}
	covered := map[Finding]bool{}
	for _, id := range ids {
		s, ok := r.sheet(ctx, id)
		if !ok {
			continue
		}
		for _, f := range fs {
			covered[f] = covered[f] || s.covers(f, now.of(f))
		}
		if !slices.ContainsFunc(fs, func(f Finding) bool { return !covered[f] }) {
			break
		}
	}
	return slices.DeleteFunc(slices.Clone(fs), func(f Finding) bool { return !covered[f] }), nil
}

// WHY: the newest approved commits, those git has, at most
// maxApprovedCommits of them.
func (r rereader) newest(ctx context.Context, trees map[string]Tree) []string {
	type dated struct {
		id string
		at int64
	}
	var commits []dated
	for id := range trees {
		if !commitID.MatchString(id) {
			continue
		}
		out, err := output(ctx, r.dir, "git", "show", "-s", "--format=%ct", id+"^{commit}")
		if at, perr := strconv.ParseInt(out, 10, 64); err == nil && perr == nil {
			commits = append(commits, dated{id, at})
		}
	}
	slices.SortFunc(commits, func(a, b dated) int { return cmp.Or(cmp.Compare(b.at, a.at), cmp.Compare(a.id, b.id)) })
	ids := make([]string, 0, maxApprovedCommits)
	for _, c := range commits[:min(len(commits), maxApprovedCommits)] {
		ids = append(ids, c.id)
	}
	return ids
}

// WHY: HEAD's findings were read against its merge base, as Run reads
// them. A program capslock can't read gains nothing it can tell, and its
// powers are left to the files.
func (r rereader) now(ctx context.Context) (headGains, error) {
	if !r.powers {
		return headGains{}, nil
	}
	base, err := r.baseOf(ctx, "HEAD")
	if err != nil {
		return headGains{}, err
	}
	before, err := r.powersOf(ctx, base)
	var after []capslock.Capability
	if err == nil {
		after, err = r.powersOf(ctx, r.dir)
	}
	if _, ok := errors.AsType[*capslock.Unreadable](err); ok {
		return headGains{}, nil
	}
	return headGains{after, gained(before, after)}, err
}

// WHY: a commit git can't find, or whose program doesn't build, covers
// nothing: a rebase can leave a commit behind, and the CI fetches it.
func (r rereader) sheet(ctx context.Context, id string) (sheetAt, bool) {
	base, err := r.baseOf(ctx, id)
	if err != nil {
		return sheetAt{}, false
	}
	dir, err := r.tree(ctx, id)
	if err != nil {
		return sheetAt{}, false
	}
	s := sheetAt{}
	if s.gained, err = r.gainedAt(ctx, base, dir); err != nil {
		return sheetAt{}, false
	}
	t := trees{head: dir, base: base, module: r.module}
	for _, p := range r.libraries {
		breaks, err := t.packageAPI(ctx, p)
		if err != nil {
			return sheetAt{}, false
		}
		s.breaks = append(s.breaks, breaks...)
	}
	return s, true
}

func (r rereader) gainedAt(ctx context.Context, base, dir string) (map[[2]string]bool, error) {
	if !r.powers {
		return map[[2]string]bool{}, nil
	}
	before, err := r.powersOf(ctx, base)
	if err != nil {
		return nil, err
	}
	after, err := r.powersOf(ctx, dir)
	return gained(before, after), err
}

func (r rereader) baseOf(ctx context.Context, rev string) (string, error) {
	base, err := r.mergeBase(ctx, rev)
	if err != nil {
		return "", err
	}
	return r.tree(ctx, base)
}

func (r rereader) mergeBase(ctx context.Context, rev string) (string, error) {
	return output(ctx, r.dir, "git", "merge-base", r.branch, rev)
}

func (r rereader) tree(ctx context.Context, rev string) (string, error) {
	if dir, ok := r.trees[rev]; ok {
		return dir, nil
	}
	dir, err := os.MkdirTemp(r.scratch, "tree-*")
	if err != nil {
		return "", fmt.Errorf("make a directory for %s: %w", rev, err)
	}
	if err := (trees{head: r.dir, base: dir, module: r.module}).extractBase(ctx, rev); err != nil {
		return "", err
	}
	r.trees[rev] = dir
	return dir, nil
}

func (r rereader) powersOf(ctx context.Context, dir string) ([]capslock.Capability, error) {
	if caps, ok := r.caps[dir]; ok {
		return caps, nil
	}
	caps, err := capslock.Own(ctx, capslock.Program{Dir: dir, Module: r.module, Systems: Systems()})
	if err != nil {
		return nil, err
	}
	r.caps[dir] = caps
	return caps, nil
}

func gained(before, after []capslock.Capability) map[[2]string]bool {
	had := map[[2]string]bool{}
	for _, c := range before {
		had[[2]string{c.Dir, c.Name}] = true
	}
	out := map[[2]string]bool{}
	for _, c := range after {
		if k := [2]string{c.Dir, c.Name}; !had[k] {
			out[k] = true
		}
	}
	return out
}

// WHY: HEAD's powers, and what each package gained against HEAD's base.
type headGains struct {
	after  []capslock.Capability
	gained map[[2]string]bool
}

// WHY: a power's finding stands at a call of the package that gains it, so
// the package is the one HEAD's powers place at that call.
func (h headGains) of(f Finding) [][2]string {
	if f.Rule != "protected-capability" {
		return nil
	}
	i := slices.IndexFunc(h.after, func(c capslock.Capability) bool { return c.File == f.File && c.Line == f.Line })
	if i < 0 {
		return nil
	}
	var out [][2]string
	for k := range h.gained {
		if k[0] == h.after[i].Dir {
			out = append(out, k)
		}
	}
	return out
}

func (s sheetAt) covers(f Finding, gains [][2]string) bool {
	if f.Rule == "protected-api" {
		return slices.Contains(s.breaks, f)
	}
	return len(gains) > 0 && !slices.ContainsFunc(gains, func(k [2]string) bool { return !s.gained[k] })
}
