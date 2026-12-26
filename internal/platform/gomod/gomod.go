// Package gomod reads modules through the go command.
package gomod

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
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

// Version returns the version of module that rev names: a release's tag,
// or the pseudo-version of a commit no release tags.
func Version(ctx context.Context, module, rev string) (string, error) {
	m, err := download(ctx, module, rev)
	if err == nil && m.Version == "" {
		err = fmt.Errorf("go mod download %s@%s: no version", module, rev)
	}
	return m.Version, err
}

type downloaded struct {
	Version string `json:"Version"`
	Dir     string `json:"Dir"`
	Origin  struct {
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
	for _, name := range []string{"LICENSE", "LICENSE.md", "LICENSE.txt", "LICENCE", "COPYING", "COPYING.md", "LICENSE-MIT", "LICENSE-APACHE"} {
		data, err := files.ReadIn(m.Dir, name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("the license of %s@%s: %w", module, version, err)
		}
		return string(data), nil
	}
	return "", nil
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
