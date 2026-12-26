package pretool

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/files"
)

// WHY: an edit writes where the system takes its path, not where its text
// points: from the agent's directory dir, through ".." and symlinks, and
// in any case on Windows and macOS. So the path is resolved as the system
// would, then read from the root of the repository that holds it, wherever
// the agent works: slash-separated and in lower case, or "" when no
// repository holds it. Nothing under .GitHub/ is the app's on Linux either.
func inRepository(dir, file string) (string, error) {
	p := filepath.FromSlash(file)
	if !filepath.IsAbs(p) {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return "", err
		}
		p = abs + string(filepath.Separator) + p
	}
	at, err := resolve(p)
	if err != nil {
		return "", err
	}
	root, err := repositoryRoot(at)
	if err != nil || root == "" {
		return "", err
	}
	rel, _ := files.Rel(root, at)
	return strings.ToLower(rel), nil
}

// WHY: the system takes each ".." after the symlinks before it, so the
// path is walked a name at a time, not cleaned first. A name that doesn't
// exist yet is a directory the edit creates, which no symlink redirects.
func resolve(p string) (string, error) {
	vol := filepath.VolumeName(p)
	out := vol + string(filepath.Separator)
	for name := range strings.SplitSeq(p[len(vol):], string(filepath.Separator)) {
		var err error
		if out, err = step(out, name); err != nil {
			return "", err
		}
	}
	return out, nil
}

// WHY: dir is resolved already, so its parent is the one the system finds.
// A symlink that leads nowhere, or round in a loop, fails: the hook can't
// tell where an edit through it would write.
func step(dir, name string) (string, error) {
	switch name {
	case "", ".":
		return dir, nil
	case "..":
		return filepath.Dir(dir), nil
	}
	p := filepath.Join(dir, name)
	_, err := os.Lstat(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return p, nil
	case err != nil:
		return "", err
	}
	return filepath.EvalSymlinks(p)
}

// WHY: a repository's root holds its .git: a directory, or a file in a
// linked worktree or a submodule.
func repositoryRoot(p string) (string, error) {
	for d := filepath.Dir(p); ; d = filepath.Dir(d) {
		_, err := os.Lstat(filepath.Join(d, ".git"))
		switch {
		case err == nil:
			return d, nil
		case !errors.Is(err, fs.ErrNotExist):
			return "", err
		case filepath.Dir(d) == d:
			return "", nil
		}
	}
}
