package staledocs

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/git"
)

// WHY: the share of changed code is counted from the commit git blame says
// last changed a doc's line: on the base, the squash that brought its
// reread, and the change's own code with it. Only a shallow clone, which
// blames each older line on its oldest commit, counts from the commit the
// line names.
type entry struct {
	line   Line
	commit string
	time   int64
}

type history struct {
	dir         string
	root        *os.Root
	base        string
	before, now map[string]entry
}

// Against returns the commit docs reread now, in the repository at dir,
// are reread against: where HEAD leaves base or, base empty, origin's
// default branch. It is empty when there is no such branch, before the
// first push say: the line then names no commit, and git blame dates it.
//
// WHY: a pull request is squashed, so its own commits leave the history
// once it merges, and the base's stay.
func Against(ctx context.Context, dir, base string) (string, error) {
	if base != "" {
		return Base(ctx, dir, base)
	}
	return defaultBase(ctx, dir), nil
}

func defaultBase(ctx context.Context, dir string) string {
	branch, err := git.DefaultBranch(ctx, dir)
	if err != nil {
		return ""
	}
	commit, err := Base(ctx, dir, branch)
	if err != nil {
		return ""
	}
	return commit
}

// Base returns the commit where HEAD, in the repository at dir, leaves the
// branch base.
func Base(ctx context.Context, dir, base string) (string, error) {
	if err := git.CheckRef(base); err != nil {
		return "", fmt.Errorf("base: %w", err)
	}
	mb, err := git.Run(ctx, dir, "merge-base", base, "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(mb), nil
}

func (h *history) rereadsAt(ctx context.Context, mb string) (map[string]entry, error) {
	there, err := git.Run(ctx, h.dir, "ls-tree", "--name-only", mb, "--", File)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(there) == "" {
		return map[string]entry{}, nil
	}
	content, err := git.Run(ctx, h.dir, "show", mb+":"+File)
	if err != nil {
		return nil, err
	}
	lines, err := parse([]byte(content))
	if err != nil {
		return nil, err
	}
	origins, err := h.blame(ctx, mb)
	if err != nil {
		return nil, err
	}
	rereads, _ := byDoc(lines, origins)
	return rereads, nil
}

// WHY: a change rereads a doc when it changes the doc's line, which the
// working tree alone says, whatever history the clone holds.
func (h *history) rereadsNow() (map[string]entry, []string, error) {
	lines, err := read(h.root)
	if err != nil {
		return nil, nil, err
	}
	rereads, skips := byDoc(lines, nil)
	return rereads, skips, nil
}

// WHY: unknown is the oldest commit of a shallow clone, which git blame
// takes for every older line's.
type origin struct {
	commit  string
	time    int64
	unknown bool
}

func byDoc(lines []numbered, origins map[int]origin) (map[string]entry, []string) {
	rereads := map[string]entry{}
	var skips []string
	for _, l := range lines {
		if l.line.Skip {
			skips = append(skips, l.line.Doc)
			continue
		}
		e := entry{line: l.line, commit: l.line.Commit}
		if o, ok := origins[l.n]; ok && (!o.unknown || e.commit == "") {
			e.commit, e.time = o.commit, o.time
		}
		rereads[l.line.Doc] = e
	}
	return rereads, skips
}

func (h *history) blame(ctx context.Context, rev string) (map[int]origin, error) {
	out, err := git.Run(ctx, h.dir, "blame", "--line-porcelain", rev, "--", File)
	if err != nil {
		return nil, err
	}
	shallow, err := git.Run(ctx, h.dir, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return nil, err
	}
	return parseBlame(out, strings.TrimSpace(shallow) == "true")
}

var blameHeader = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64}) \d+ (\d+)`)

// WHY: --line-porcelain repeats a commit's fields before each line it
// last changed, so a line's commit and time are the ones read above it.
// It marks a commit whose parents the clone lacks "boundary": in a full
// clone, only the first, which did write the lines it is blamed for.
func parseBlame(out string, shallow bool) (map[int]origin, error) {
	origins := map[int]origin{}
	var o origin
	n := 0
	for l := range strings.SplitSeq(out, "\n") {
		var err error
		switch m := blameHeader.FindStringSubmatch(l); {
		case strings.HasPrefix(l, "\t"):
			origins[n] = o
		case m != nil:
			o.commit, o.unknown = m[1], false
			n, err = strconv.Atoi(m[2])
		case l == "boundary":
			o.unknown = shallow
		case strings.HasPrefix(l, "committer-time "):
			o.time, err = strconv.ParseInt(strings.TrimPrefix(l, "committer-time "), 10, 64)
		}
		if err != nil {
			return nil, fmt.Errorf("git blame: %q: %w", l, err)
		}
	}
	return origins, nil
}
