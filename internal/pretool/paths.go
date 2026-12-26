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
// would, at, then read from the root of the repository that holds it,
// wherever the agent works: rel, slash-separated and in lower case, or ""
// when no repository holds it. Nothing under .GitHub/ is the app's on
// Linux either.
func inRepository(dir, file string) (at, rel string, err error) {
	p := filepath.FromSlash(file)
	if !filepath.IsAbs(p) {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return "", "", err
		}
		p = abs + string(filepath.Separator) + p
	}
	if at, err = resolve(p); err != nil {
		return "", "", err
	}
	root, err := repositoryRoot(at)
	if err != nil || root == "" {
		return at, "", err
	}
	rel, _ = files.Rel(root, at)
	return at, fold(rel), nil
}

// WHY: strings.EqualFold leaves ı and I apart, which the file systems that
// fold case take as one letter: upper case first brings them together.
func fold(s string) string {
	return strings.ToLower(strings.ToUpper(s))
}

// WHY: git reads its hooks, and core.hooksPath, from its own directory:
// an edit there could silence the checks before a commit, in any
// repository, a worktree's main checkout included.
func inGitDir(at string) bool {
	for name := range strings.SplitSeq(filepath.ToSlash(at), "/") {
		if fold(name) == ".git" {
			return true
		}
	}
	return false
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
	p, err := lookup(dir, name)
	if err != nil || p == "" {
		return filepath.Join(dir, name), err
	}
	return filepath.EvalSymlinks(p)
}

// WHY: Windows and macOS find a name in any case, and the image resolves
// their paths: an entry that differs only in case is the one they reach.
// "" when dir holds neither.
func lookup(dir, name string) (string, error) {
	p := filepath.Join(dir, name)
	_, err := os.Lstat(p)
	switch {
	case err == nil:
		return p, nil
	case !errors.Is(err, fs.ErrNotExist):
		return "", err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	for _, e := range entries {
		if strings.EqualFold(e.Name(), name) || fold(e.Name()) == fold(name) {
			return filepath.Join(dir, e.Name()), nil
		}
	}
	return "", err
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
