// Package guard checks a change against the rules no linter can see: what
// it adds that hides code from the checks, which protected files it
// touches, and how big it is (criteria T2 and T3).
package guard

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/git"
	"golang.org/x/mod/modfile"
)

// Line is one added line: its number in the new file and its text.
type Line = git.Line

// File is one file the change touches.
type File struct {
	Path    string
	OldPath string // the path before a rename, else empty
	Status  byte   // 'A' added, 'M' modified, 'D' deleted, 'R' renamed
	Added   []Line
	Removed int
	Gone    []string // the removed lines' text
}

// Diff is a change: every file it touches, the commit it starts from, and
// the Go module it changes.
type Diff struct {
	Files      []File
	Base       string // base's merge base with HEAD, set by Read
	Module     string // the path the base's go.mod at the root names, set by Read
	HeadModule string // the path the root go.mod names now, set by Read
}

// AddedLines returns the numbers of the lines d adds to each file keep
// takes, by path, deleted files left out.
func (d Diff) AddedLines(keep func(path string) bool) map[string][]int {
	out := map[string][]int{}
	for _, f := range d.Files {
		if f.Status == 'D' || !keep(f.Path) {
			continue
		}
		for _, l := range f.Added {
			out[f.Path] = append(out[f.Path], l.N)
		}
	}
	return out
}

// IsProductionGo reports whether p is a Go file the program is built
// from: neither a test nor under testdata.
func IsProductionGo(p string) bool {
	return strings.HasSuffix(p, ".go") && !isTestFile(p)
}

// Read returns the change from base's merge base to the working tree of
// the git repository at dir: commits, staged and unstaged edits, and new
// files git doesn't track yet.
//
// WHY: an agent runs the checks before it commits; a guard that read
// commits only passed work it never saw.
func Read(ctx context.Context, dir, base string) (Diff, error) {
	if err := git.CheckRef(base); err != nil {
		return Diff{}, fmt.Errorf("base: %w", err)
	}
	mb, err := git.Run(ctx, dir, "merge-base", base, "HEAD")
	if err != nil {
		return Diff{}, err
	}
	d, err := readTracked(ctx, dir, strings.TrimSpace(mb))
	if err != nil {
		return Diff{}, err
	}
	untracked, err := readUntracked(ctx, dir)
	if err != nil {
		return Diff{}, err
	}
	d.Files = append(d.Files, untracked...)
	d.Base = strings.TrimSpace(mb)
	d.Module = baseModule(ctx, dir, d.Base)
	top, err := git.Run(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return Diff{}, err
	}
	d.HeadModule, err = headModule(strings.TrimSpace(top))
	return d, err
}

// WHY: the module is read as the base has it, so a change can't rename
// its way into Rumblestrip's rules. A base with no go.mod at the root, or
// one git can't show, names no module: an app's rules, the stricter,
// apply.
func baseModule(ctx context.Context, dir, base string) string {
	data, err := git.Run(ctx, dir, "show", base+":go.mod")
	if err != nil {
		return ""
	}
	return modfile.ModulePath([]byte(data))
}

// WHY: the head's module path is read as the base's is, from the root
// go.mod, so a rename shows whatever the line looks like.
func headModule(top string) (p string, err error) {
	root, err := os.OpenRoot(top)
	if err != nil {
		return "", fmt.Errorf("open %s: %w", top, err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	data, err := root.ReadFile("go.mod")
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read go.mod: %w", err)
	}
	return modfile.ModulePath(data), nil
}

func readTracked(ctx context.Context, dir, from string) (Diff, error) {
	status, err := git.Diff(ctx, dir, "--name-status", "-z", "-M", from)
	if err != nil {
		return Diff{}, err
	}
	patch, err := git.Diff(ctx, dir, "-U0", "--no-prefix", "-M", from)
	if err != nil {
		return Diff{}, err
	}
	return Parse(status, patch)
}

func readUntracked(ctx context.Context, dir string) (files []File, err error) {
	out, err := git.Run(ctx, dir, "ls-files", "-z", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", dir, err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	for p := range strings.SplitSeq(strings.TrimSuffix(out, "\x00"), "\x00") {
		if p == "" {
			continue
		}
		data, err := root.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", p, err)
		}
		files = append(files, File{Path: p, Status: 'A', Added: linesOf(string(data))})
	}
	return files, nil
}

func linesOf(text string) []Line {
	var out []Line
	for l := range strings.Lines(text) {
		out = append(out, Line{N: len(out) + 1, Text: strings.TrimRight(l, "\r\n")})
	}
	return out
}

// Parse builds a Diff from the output of git diff --name-status -z and
// -U0 --no-prefix, both with -M, as git.Diff runs them.
func Parse(status, patch string) (Diff, error) {
	files, err := parseStatus(status)
	if err != nil {
		return Diff{}, err
	}
	p, err := git.ParsePatch(patch)
	if err != nil {
		return Diff{}, err
	}
	listed := map[string]bool{}
	for i := range files {
		listed[files[i].Path] = true
		files[i].Added = p.Added[files[i].Path]
		files[i].Gone = p.Gone[files[i].Path]
		files[i].Removed = len(files[i].Gone)
	}
	for _, f := range p.Files() {
		if !listed[f] {
			return Diff{}, fmt.Errorf("git diff: the patch changes %q, which --name-status doesn't list", f)
		}
	}
	return Diff{Files: files}, nil
}

// WHY: with -z, git gives each name as it is, whatever it holds: a status,
// then the path, or for a rename or a copy the path before and after.
func parseStatus(out string) ([]File, error) {
	if out == "" {
		return nil, nil
	}
	fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	var files []File
	for len(fields) > 0 {
		f, n, err := statusEntry(fields)
		if err != nil {
			return nil, err
		}
		files, fields = append(files, f), fields[n:]
	}
	return files, nil
}

func statusEntry(fields []string) (File, int, error) {
	status := fields[0]
	paths := 1
	if strings.HasPrefix(status, "R") || strings.HasPrefix(status, "C") {
		paths = 2
	}
	if status == "" || len(fields) <= paths {
		return File{}, 0, fmt.Errorf("git diff --name-status: status %q names no path", status)
	}
	f := File{Status: status[0], Path: fields[paths]}
	if f.Status == 'R' {
		f.OldPath = fields[1]
	}
	return f, paths + 1, nil
}
