package gobuild_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/gobuild"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// WHY: the template's one program links the MCP library through its
// module's contract, not in main: it is a server all the same.
func TestProgramsFindsEachProgramAndWhetherItServesMCP(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "template")
	progs, err := gobuild.Programs(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	notes := gobuild.Program{Module: dir, Dir: "cmd/notes", MCP: true}
	if !slices.Equal(progs, []gobuild.Program{notes}) {
		t.Fatalf("Programs = %+v", progs)
	}
	bin, err := notes.Build(t.Context(), t.TempDir())
	if err != nil || bin == "" {
		t.Fatalf("Build = %q, %v", bin, err)
	}
	home := t.TempDir()
	out, err := run.Run(t.Context(), gobuild.Fresh(home, bin, "--help"))
	if err != nil || out.Code != 0 || !strings.Contains(string(out.Stdout), "notes") {
		t.Errorf("notes --help: %v, %+v", err, out)
	}
}

// WHY: a program that doesn't build is go test's to report: Build says so
// with no file, and no error of its own.
func TestAProgramThatDoesntBuildHasNoFile(t *testing.T) {
	broken := gobuild.Program{Module: filepath.Join("..", "..", "..", "template"), Dir: "cmd/none"}
	if bin, err := broken.Build(t.Context(), t.TempDir()); bin != "" || err != nil {
		t.Errorf("Build = %q, %v; want no file and no error", bin, err)
	}
}
