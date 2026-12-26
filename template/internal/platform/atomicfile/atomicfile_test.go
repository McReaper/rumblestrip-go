package atomicfile_test

import (
	"errors"
	"io/fs"
	"os"
	"runtime"
	"testing"

	"github.com/McReaper/rumblestrip-go/template/internal/platform/atomicfile"
	"github.com/google/go-cmp/cmp"
)

func openRoot(t *testing.T) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	return root
}

// WHY: the temporary file is gone once Create returns, whatever happened:
// the directory holds the files written, and nothing else.
func names(t *testing.T, root *os.Root) []string {
	t.Helper()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	return got
}

func TestCreateWritesTheWholeFileForItsOwnerAlone(t *testing.T) {
	root := openRoot(t)
	if err := atomicfile.Create(root, "a.json", []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	data, err := root.ReadFile("a.json")
	if err != nil || string(data) != `{"a":1}` {
		t.Fatalf("a.json = %q, %v", data, err)
	}
	if diff := cmp.Diff([]string{"a.json"}, names(t, root)); diff != "" {
		t.Errorf("files (-want +got):\n%s", diff)
	}
	fi, err := root.Stat("a.json")
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", fi.Mode().Perm())
	}
}

func TestCreateNeverReplacesAFile(t *testing.T) {
	root := openRoot(t)
	if err := atomicfile.Create(root, "a.json", []byte("first")); err != nil {
		t.Fatal(err)
	}
	if err := atomicfile.Create(root, "a.json", []byte("second")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("the second Create: err = %v, want fs.ErrExist", err)
	}
	if data, err := root.ReadFile("a.json"); err != nil || string(data) != "first" {
		t.Errorf("a.json = %q, %v; want the first write kept", data, err)
	}
	if diff := cmp.Diff([]string{"a.json"}, names(t, root)); diff != "" {
		t.Errorf("files (-want +got):\n%s", diff)
	}
}

func TestCreateInAMissingDirectoryFailsAndWritesNothing(t *testing.T) {
	root := openRoot(t)
	if err := atomicfile.Create(root, "missing/a.json", []byte("x")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want fs.ErrNotExist", err)
	}
	if got := names(t, root); len(got) != 0 {
		t.Errorf("files = %q, want none", got)
	}
}
