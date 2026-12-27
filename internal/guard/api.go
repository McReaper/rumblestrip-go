package guard

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"

	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// WHY: only pkg/ holds libraries other programs import, and only an
// incompatible change breaks them: that one is the owner's call (E5). An
// app's contract with its users is its spec.
func apiChanges(ctx context.Context, r *reading) (items []Finding, err error) {
	pkgs := libraryPackages(r.d)
	if len(pkgs) == 0 {
		return nil, nil
	}
	module, err := modulePath(r.Dir)
	if err != nil {
		return nil, err
	}
	old, err := r.baseTree(ctx)
	if err != nil {
		return nil, err
	}
	t := trees{head: r.Dir, base: old, module: module}
	for _, p := range pkgs {
		more, err := t.packageAPI(ctx, p)
		if err != nil {
			return nil, err
		}
		items = append(items, more...)
	}
	return items, nil
}

func libraryPackages(d Diff) []string {
	var out []string
	for _, f := range d.Files {
		p := path.Dir(f.Path)
		if strings.HasPrefix(f.Path, "pkg/") && path.Ext(f.Path) == ".go" && !strings.HasSuffix(f.Path, "_test.go") && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

// WHY: the change's module at head, its base's tree extracted beside it,
// and the module's path, which apidiff names packages by.
type trees struct {
	head, base, module string
}

// WHY: the base's API is exported beside its tree, never into it: the
// powers and the MCP tools read the tree next.
func (t trees) packageAPI(ctx context.Context, p string) (_ []Finding, err error) {
	before, after := hasGo(filepath.Join(t.base, p)), hasGo(filepath.Join(t.head, p))
	switch {
	case !before:
		return nil, nil
	case !after:
		return []Finding{apiBreak(p, "the package is removed")}, nil
	}
	scratch, err := os.MkdirTemp("", "rumblestrip-api-*")
	if err != nil {
		return nil, fmt.Errorf("make the API's directory: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(scratch)) }()
	export := filepath.Join(scratch, "export")
	if _, err := output(ctx, t.base, "apidiff", "-w", export, t.module+"/"+p); err != nil {
		return nil, err
	}
	out, err := output(ctx, t.head, "apidiff", export, t.module+"/"+p)
	if err != nil {
		return nil, err
	}
	return apidiffItems(p, out), nil
}

func apidiffItems(p, out string) []Finding {
	var items []Finding
	incompatible := false
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		switch {
		case line == "Incompatible changes:" || line == "Compatible changes:":
			incompatible = line == "Incompatible changes:"
		case strings.HasPrefix(line, "- ") && incompatible:
			items = append(items, apiBreak(p, strings.TrimPrefix(line, "- ")))
		}
	}
	return items
}

func apiBreak(p, what string) Finding {
	return Finding{
		Rule: "protected-api", Criterion: "E5", File: p, Subject: "an incompatible change to the library's API, " + what,
		Fix: "every program that imports it breaks; the owner approves it",
	}
}

func hasGo(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(entries, func(e os.DirEntry) bool {
		return !e.IsDir() && path.Ext(e.Name()) == ".go" && !strings.HasSuffix(e.Name(), "_test.go")
	})
}

func output(ctx context.Context, dir string, argv ...string) (string, error) {
	out, err := run.Command(ctx, dir, argv...)
	if err != nil {
		return "", err
	}
	if out.Code != 0 {
		return "", fmt.Errorf("%s: exit %d: %s", strings.Join(argv, " "), out.Code, strings.TrimSpace(string(out.Stderr)))
	}
	return strings.TrimSpace(string(out.Stdout)), nil
}

// WHY: the module's path and Go are its go.mod's module and go lines. The
// go command would first fetch the Go the go line names, and one it can't
// fetch, far off or offline, would stop the guard: it says instead that
// the program's powers can't be read, and the owner approves.
type goMod struct {
	path, goVersion string
}

func readGoMod(dir string) (_ goMod, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return goMod{}, fmt.Errorf("open %s: %w", dir, err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	data, err := root.ReadFile("go.mod")
	if err != nil {
		return goMod{}, fmt.Errorf("the module's path: %w", err)
	}
	f, err := modfile.ParseLax("go.mod", data, nil)
	switch {
	case err != nil:
		return goMod{}, fmt.Errorf("the module's path: %w", err)
	case f.Module == nil:
		return goMod{}, errors.New("the module's path: go.mod has no module line")
	case f.Go == nil:
		return goMod{path: f.Module.Mod.Path}, nil
	}
	return goMod{f.Module.Mod.Path, f.Go.Version}, nil
}

func modulePath(dir string) (string, error) {
	m, err := readGoMod(dir)
	return m.path, err
}

// WHY: a run of the guard reads the change once, and the base's tree once
// too, extracted by the first rule that compares with it.
type reading struct {
	Change
	d    Diff
	tree string
	err  error
}

func (r *reading) baseTree(ctx context.Context) (string, error) {
	if r.tree == "" && r.err == nil {
		r.tree, r.err = extractTree(ctx, r.Dir, r.d.Base)
	}
	return r.tree, r.err
}

func (r *reading) remove() error {
	if r.tree == "" {
		return nil
	}
	return os.RemoveAll(r.tree)
}

func extractTree(ctx context.Context, head, commit string) (string, error) {
	dir, err := os.MkdirTemp("", "rumblestrip-base-*")
	if err != nil {
		return "", fmt.Errorf("make the base's directory: %w", err)
	}
	if err := (trees{head: head, base: dir}).extractBase(ctx, commit); err != nil {
		return "", errors.Join(err, os.RemoveAll(dir))
	}
	return dir, nil
}

// WHY: git archive writes the base's tree without touching the repository:
// a worktree would add to .git while the agent works in it.
func (t trees) extractBase(ctx context.Context, base string) (err error) {
	out, err := run.Command(ctx, t.head, "git", "archive", "--format=tar", base)
	if err != nil {
		return err
	}
	if out.Code != 0 {
		return fmt.Errorf("git archive %s: exit %d: %s", base, out.Code, strings.TrimSpace(string(out.Stderr)))
	}
	root, err := os.OpenRoot(t.base)
	if err != nil {
		return fmt.Errorf("open %s: %w", t.base, err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	tr := tar.NewReader(bytes.NewReader(out.Stdout))
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read the base's archive: %w", err)
		}
		if err := extract(root, h, tr); err != nil {
			return err
		}
	}
}

func extract(root *os.Root, h *tar.Header, r io.Reader) error {
	switch h.Typeflag {
	case tar.TypeDir:
		if err := root.MkdirAll(h.Name, 0o750); err != nil {
			return fmt.Errorf("extract %s: %w", h.Name, err)
		}
	case tar.TypeReg:
		data, err := io.ReadAll(r)
		if err != nil {
			return fmt.Errorf("extract %s: %w", h.Name, err)
		}
		if err := root.MkdirAll(path.Dir(h.Name), 0o750); err != nil {
			return fmt.Errorf("extract %s: %w", h.Name, err)
		}
		if err := root.WriteFile(h.Name, data, 0o600); err != nil {
			return fmt.Errorf("extract %s: %w", h.Name, err)
		}
	}
	return nil
}
