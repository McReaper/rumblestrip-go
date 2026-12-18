package gomod_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/McReaper/rumblestrip-go/internal/platform/gomod"
)

const (
	cmpZip  = "github.com/google/go-cmp v0.7.0 h1:wk8382ETsv4JYUZwIsn6YpYiWiBsYLSJiTsyBybVuN8="
	cmpMod  = "github.com/google/go-cmp v0.7.0/go.mod h1:pXiqmnSA92OHEEa9HXL2W4E7lf9JzCmGVUdgjX3N/iU="
	cmpSum  = cmpZip + "\n" + cmpMod + "\n"
	usesCmp = "package m\n\nimport \"github.com/google/go-cmp/cmp\"\n\nvar _ = cmp.Diff\n"
)

// WHY: go-cmp is in the module cache, since Rumblestrip depends on it. With
// the proxy and the checksum database off, go mod tidy reads the cache and
// needs no network. The go line is old enough for any toolchain.
func module(t *testing.T, files map[string]string) string {
	t.Helper()
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOSUMDB", "off")
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestTidyNamesEachLineGoModTidyWouldChange(t *testing.T) {
	for _, c := range []struct {
		name  string
		files map[string]string
		want  []gomod.Change
	}{
		{"tidy", map[string]string{
			"go.mod": "module example.com/m\n\ngo 1.22\n\nrequire github.com/google/go-cmp v0.7.0\n",
			"go.sum": cmpSum, "m.go": usesCmp,
		}, nil},
		{"a module the code doesn't use", map[string]string{
			"go.mod": "module example.com/m\n\ngo 1.22\n\nrequire github.com/google/go-cmp v0.7.0\n",
			"go.sum": cmpSum, "m.go": "package m\n",
		}, []gomod.Change{
			{File: "go.mod", Line: 4},
			{File: "go.mod", Line: 5, Text: "require github.com/google/go-cmp v0.7.0"},
			{File: "go.sum", Line: 1, Text: cmpZip},
			{File: "go.sum", Line: 2, Text: cmpMod},
		}},
		{"a direct module marked indirect", map[string]string{
			"go.mod": "module example.com/m\n\ngo 1.22\n\nrequire github.com/google/go-cmp v0.7.0 // indirect\n",
			"go.sum": cmpSum, "m.go": usesCmp,
		}, []gomod.Change{
			{File: "go.mod", Line: 5, Text: "require github.com/google/go-cmp v0.7.0 // indirect"},
			{File: "go.mod", Line: 5, Added: true, Text: "require github.com/google/go-cmp v0.7.0"},
		}},
		{"no go.sum", map[string]string{
			"go.mod": "module example.com/m\n\ngo 1.22\n\nrequire github.com/google/go-cmp v0.7.0\n",
			"m.go":   usesCmp,
		}, []gomod.Change{
			{File: "go.sum", Line: 0, Added: true, Text: cmpZip},
			{File: "go.sum", Line: 0, Added: true, Text: cmpMod},
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := gomod.Tidy(t.Context(), module(t, c.files))
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(c.want, got); diff != "" {
				t.Errorf("Tidy (-want +got):\n%s", diff)
			}
		})
	}
}

func TestTidyFailsWhenGoModTidyCantRun(t *testing.T) {
	_, err := gomod.Tidy(t.Context(), module(t, map[string]string{"m.go": "package m\n"}))
	if err == nil || !strings.Contains(err.Error(), "go.mod file not found") {
		t.Errorf("err = %v, want go's reason", err)
	}
}
