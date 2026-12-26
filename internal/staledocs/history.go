package staledocs

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/git"
)

// WHY: the share of changed code is counted from the commit a line names.
// A line from before lines named one is read as it was: from the commit
// git blame says last changed it.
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
	origins, err := h.blame(ctx, mb, lines)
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

type origin struct {
	commit string
	time   int64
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
		if e.commit == "" {
			o := origins[l.n]
			e.commit, e.time = o.commit, o.time
		}
		rereads[l.line.Doc] = e
	}
	return rereads, skips
}

// WHY: git blame runs only for a line that names no commit, since a
// shallow clone blames every older line on its oldest commit.
func (h *history) blame(ctx context.Context, rev string, lines []numbered) (map[int]origin, error) {
	if !slices.ContainsFunc(lines, func(l numbered) bool { return !l.line.Skip && l.line.Commit == "" }) {
		return map[int]origin{}, nil
	}
	out, err := git.Run(ctx, h.dir, "blame", "--line-porcelain", rev, "--", File)
	if err != nil {
		return nil, err
	}
	return parseBlame(out)
}

var blameHeader = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64}) \d+ (\d+)`)

// WHY: --line-porcelain repeats a commit's fields before each line it
// last changed, so a line's commit and time are the ones read above it.
func parseBlame(out string) (map[int]origin, error) {
	origins := map[int]origin{}
	var o origin
	n := 0
	for l := range strings.SplitSeq(out, "\n") {
		var err error
		switch m := blameHeader.FindStringSubmatch(l); {
		case strings.HasPrefix(l, "\t"):
			origins[n] = o
		case m != nil:
			o.commit = m[1]
			n, err = strconv.Atoi(m[2])
		case strings.HasPrefix(l, "committer-time "):
			o.time, err = strconv.ParseInt(strings.TrimPrefix(l, "committer-time "), 10, 64)
		}
		if err != nil {
			return nil, fmt.Errorf("git blame: %q: %w", l, err)
		}
	}
	return origins, nil
}
