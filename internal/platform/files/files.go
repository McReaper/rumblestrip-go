// Package files holds the file plumbing Rumblestrip's packages share: a
// temporary file for a tool to read, a file read under a root, the files
// in a folder, and a path relative to a root.
package files

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ReadIn returns the content of the file name under dir. A name that
// leaves dir, through .. or a link, is refused.
func ReadIn(dir, name string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	data, err := root.ReadFile(name)
	return data, errors.Join(err, root.Close())
}

// Names returns the names in dir, of files and folders alike.
func Names(dir string) ([]string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	f, err := root.Open(".")
	if err != nil {
		return nil, errors.Join(err, root.Close())
	}
	names, err := f.Readdirnames(-1)
	return names, errors.Join(err, f.Close(), root.Close())
}

// WriteTemp writes data to a new temporary file named after pattern, as
// os.CreateTemp names it, and returns its path. The caller removes it.
func WriteTemp(pattern string, data []byte) (string, error) {
	f, err := os.CreateTemp("", pattern)
	if err != nil {
		return "", fmt.Errorf("write a temporary file: %w", err)
	}
	_, werr := f.Write(data)
	if err := errors.Join(werr, f.Close()); err != nil {
		return "", errors.Join(fmt.Errorf("write %s: %w", f.Name(), err), os.Remove(f.Name()))
	}
	return f.Name(), nil
}

// Rel returns path relative to root, slash-separated, and whether path lies
// inside root.
func Rel(root, path string) (string, bool) {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return "", false
	}
	rel = filepath.ToSlash(rel)
	if rel == ".." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	return rel, true
}
