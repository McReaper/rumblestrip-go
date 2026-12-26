// Package gomod reads modules through the go command.
package gomod

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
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
// command runs outside any module, so no go.mod picks its toolchain.
func Version(ctx context.Context, module, query string) (string, error) {
	o, err := run.Command(ctx, os.TempDir(), "go", "list", "-m", "-json", module+"@"+query)
	if err != nil {
		return "", err
	}
	if o.Code != 0 {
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
