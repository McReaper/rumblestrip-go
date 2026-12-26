// Package gomod reads modules through the go command.
package gomod

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/files"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// Commit returns the commit module's version names, from the module proxy's
// record of where the version came from.
func Commit(ctx context.Context, module, version string) (string, error) {
	m, err := download(ctx, module, version)
	if err == nil && len(m.Origin.Hash) != 40 {
		err = fmt.Errorf("go mod download %s@%s: no commit", module, version)
	}
	return m.Origin.Hash, err
}

// Version returns the version the module proxy gives module at query, a
// commit or a tag: a commit a release tags reads as that tag. The go
// command runs in a directory of its own, on the local toolchain, with no
// workspace and no flags: no go.mod or go.work around it picks what runs.
// A deadline that passes is the error.
func Version(ctx context.Context, module, query string) (v string, err error) {
	dir, err := os.MkdirTemp("", "rumblestrip-version")
	if err != nil {
		return "", fmt.Errorf("go list -m %s@%s: %w", module, query, err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	o, err := run.Run(ctx, run.Cmd{Dir: dir, Env: []string{"GOTOOLCHAIN=local", "GOWORK=off", "GOFLAGS="}, Argv: []string{"go", "list", "-m", "-json", module + "@" + query}})
	switch {
	case err != nil:
		return "", err
	case o.Code != 0:
		return "", fmt.Errorf("go list -m %s@%s: %s", module, query, strings.TrimSpace(string(o.Stderr)+string(o.Stdout)))
	}
	var m struct {
		Version string `json:"Version"`
	}
	if err := json.Unmarshal(o.Stdout, &m); err != nil {
		return "", fmt.Errorf("go list -m %s@%s: %w", module, query, err)
	}
	return m.Version, nil
}

type downloaded struct {
	Dir    string `json:"Dir"`
	Origin struct {
		Hash string `json:"Hash"`
	} `json:"Origin"`
}

// License returns the text of the license file at the root of module at
// version, or "" when it has none.
func License(ctx context.Context, module, version string) (string, error) {
	m, err := download(ctx, module, version)
	if err != nil {
		return "", err
	}
	names, err := files.Names(m.Dir)
	if err != nil {
		return "", fmt.Errorf("the license of %s@%s: %w", module, version, err)
	}
	var first error
	for _, name := range licenseFiles(names) {
		data, err := files.ReadIn(m.Dir, name)
		if err == nil {
			return string(data), nil
		}
		if first == nil {
			first = fmt.Errorf("the license of %s@%s: %w", module, version, err)
		}
	}
	return "", first
}

// WHY: a module names its license file as it likes, in any case: LICENSE,
// License, LICENSE.rst, COPYING. Its names that read as one come in this
// order, the first that reads wins: a folder named license doesn't.
func licenseFiles(names []string) []string {
	known := []string{
		"LICENSE", "LICENSE.md", "LICENSE.txt", "LICENSE.rst", "LICENCE", "LICENCE.md", "LICENCE.txt",
		"COPYING", "COPYING.md", "COPYING.txt", "LICENSE-MIT", "LICENSE-APACHE",
	}
	rank := func(name string) int {
		return slices.IndexFunc(known, func(k string) bool { return strings.EqualFold(k, name) })
	}
	found := slices.DeleteFunc(slices.Clone(names), func(name string) bool { return rank(name) < 0 })
	slices.SortStableFunc(found, func(a, b string) int { return cmp.Compare(rank(a), rank(b)) })
	return found
}

func download(ctx context.Context, module, version string) (downloaded, error) {
	o, err := run.Command(ctx, ".", "go", "mod", "download", "-json", module+"@"+version)
	if err != nil {
		return downloaded{}, err
	}
	if o.Code != 0 {
		return downloaded{}, fmt.Errorf("go mod download %s@%s: %s", module, version, strings.TrimSpace(string(o.Stderr)+string(o.Stdout)))
	}
	var m downloaded
	if err := json.Unmarshal(o.Stdout, &m); err != nil {
		return downloaded{}, fmt.Errorf("go mod download %s@%s: %w", module, version, err)
	}
	return m, nil
}
