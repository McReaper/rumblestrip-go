package files_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/files"
)

func TestWriteTempWritesTheData(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	path, err := files.WriteTemp("rumblestrip-test-*.txt", []byte("data"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "data" || filepath.Ext(path) != ".txt" {
		t.Errorf("WriteTemp wrote %q to %s", got, path)
	}
}

func TestRelSaysWhetherThePathIsInsideTheRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "app")
	for _, c := range []struct {
		path   string
		want   string
		inside bool
	}{
		{filepath.Join(root, "internal", "x.go"), "internal/x.go", true},
		{root, ".", true},
		{filepath.Join(root, "..dot", "x.go"), "..dot/x.go", true},
		{filepath.Join(root, "..", "other", "x.go"), "", false},
		{filepath.Dir(root), "", false},
		{"relative/x.go", "", false},
	} {
		got, inside := files.Rel(root, c.path)
		if got != c.want || inside != c.inside {
			t.Errorf("Rel(%s) = %q, %v; want %q, %v", c.path, got, inside, c.want, c.inside)
		}
	}
}

func TestNamesListsTheFilesAndFolders(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "License"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "docs"), 0o750); err != nil {
		t.Fatal(err)
	}
	got, err := files.Names(dir)
	slices.Sort(got)
	if err != nil || !slices.Equal(got, []string{"License", "docs"}) {
		t.Errorf("Names = %q, %v; want [License docs]", got, err)
	}
}
