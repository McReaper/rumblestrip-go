package check_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/check"
	"github.com/google/go-cmp/cmp"
)

// WHY: a module whose tests fail each way go test can tell, but a build: a
// check at its line, in a subtest, in a helper of another package, and a
// TestMain that stops with nothing at a line. The spec's package fails
// too, and the spec gate's alone to report.
func failingModule() map[string]string {
	return map[string]string{
		"go.mod":                           "module example.com/app\n\ngo 1.25\n",
		"internal/notes/notes.go":          "package notes\n\nfunc Title(s string) string { return s }\n",
		"internal/notes/notes_test.go":     notesTest,
		"internal/testkit/kit.go":          "package testkit\n\nimport \"testing\"\n\nfunc Refuse(t *testing.T) {\n\tt.Error(\"the kit refused\")\n}\n",
		"internal/boot/boot_test.go":       "package boot\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestMain(m *testing.M) {\n\tfmt.Println(\"no database to test against\")\n\tos.Exit(1)\n}\n",
		"features/steps/steps_test.go":     "package steps\n\nimport \"testing\"\n\nfunc TestScenarios(t *testing.T) { t.Error(\"a scenario fails\") }\n",
		"internal/passing/passing_test.go": "package passing\n\nimport \"testing\"\n\nfunc TestPasses(t *testing.T) {}\n",
	}
}

const notesTest = `package notes_test

import (
	"testing"

	"example.com/app/internal/notes"
	"example.com/app/internal/testkit"
)

func TestTitle(t *testing.T) {
	if got := notes.Title("a"); got != "b" {
		t.Errorf("Title = %q, want %q", got, "b")
	}
}

func TestSubtests(t *testing.T) {
	t.Run("an empty title", func(t *testing.T) {
		t.Error("refused")
	})
}

func TestKit(t *testing.T) {
	testkit.Refuse(t)
}
`

// WHY: the owner's summary and the annotations say what broke, at the
// line of the check that failed, from the module's root: the Tests gate
// reads it from go test's events.
func TestTheTestsGateSaysWhichTestFailedWhereAndWhy(t *testing.T) {
	want := []string{
		"internal/boot: the package's tests failed: no database to test against",
		"internal/notes/notes_test.go:12: TestTitle: Title = \"a\", want \"b\"",
		"internal/notes/notes_test.go:18: TestSubtests/an_empty_title: refused",
		"internal/notes: TestKit: the kit refused",
	}
	if diff := cmp.Diff(want, testFindings(t, failingModule())); diff != "" {
		t.Errorf("findings (-want +got):\n%s", diff)
	}
}

// WHY: a package that doesn't build fails with nothing to say: the
// compiler's errors say why, at their lines. A package whose TestMain
// stops keeps its own reason.
func TestTheTestsGateSaysWhyAPackageDoesntBuild(t *testing.T) {
	got := testFindings(t, map[string]string{
		"go.mod":                         "module example.com/app\n\ngo 1.25\n",
		"internal/broken/broken.go":      "package broken\n\nfunc F() int { return missing }\n",
		"internal/broken/broken_test.go": "package broken\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) { F() }\n",
		"internal/boot/boot_test.go":     failingModule()["internal/boot/boot_test.go"],
	})
	want := []string{
		"internal/boot: the package's tests failed: no database to test against",
		"internal/broken/broken.go:3: build: undefined: missing",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("findings (-want +got):\n%s", diff)
	}
}

func testFindings(t *testing.T, module map[string]string) []string {
	t.Helper()
	dir := t.TempDir()
	writeTree(t, dir, module)
	rs, err := check.Run(t.Context(), check.Options{Dir: dir, Only: []string{"go-test"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 1 || rs[0].Err != nil {
		t.Fatalf("Run = %+v, want the Tests gate's findings", rs)
	}
	return slices.Sorted(slices.Values(lines(rs[0].Findings)))
}

// WHY: the findings as the log prints them, a line each.
func lines[F any](findings []F) []string {
	out := make([]string, 0, len(findings))
	for _, f := range findings {
		out = append(out, fmt.Sprint(f))
	}
	return out
}

func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
