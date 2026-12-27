package mutesting_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/mutesting"
)

type reportEntry struct {
	Mutator struct {
		Name string `json:"mutatorName"`
		File string `json:"originalFilePath"`
		Line int    `json:"originalStartLine"`
	} `json:"mutator"`
	Diff string `json:"diff"`
}

// WHY: go-mutesting reports a branch/if mutant at the first line it
// changed, the return's. Each case gives that line in its source.
type withSource struct {
	name, mutator, src string
	line               int
	drops              bool
}

const checks = `package a

func parse(c client, dir string, n int) (int, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return 0, fmt.Errorf("create %s: %w", dir, err)
	}
	v, err := c.Get(n)
	if err != nil {
		return 0, err
	}
	if tooMany(n) || err != nil {
		return 0, err
	}
	if errors.Is(err, fs.ErrExist) {
		return 0, fmt.Errorf("note %d already exists", n)
	}
	if err != nil {
		log(err)
		return 0, err
	}
	if err != nil {
		return 0, ErrNoKey
	}
	if n == 0 {
		v = 1
	} else if err != nil {
		return 0, err
	}
	if err != nil {
		return 0, wrap("open", err)
	}
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	if err != nil {
		return 0, classify(404, err)
	}
	if err != nil {
		return 0, wrap(doSomething(), err)
	}
	if err != nil {
		return 0, fmt.Errorf("get %s: %w", label(n), err)
	}
	return v, nil
}
`

const paths = `package a

func run(op string, ch chan error) error {
	switch op {
	case "save":
		err := save()
		if err != nil {
			return err
		}
	}
	select {
	case err := <-ch:
		if err != nil {
			return err
		}
	default:
	}
	err := load()
	if err != nil {
		return fmt.Errorf(
			"load: %w",
			err,
		)
	}
	return nil
}
`

func TestAMutantThatOnlyDropsAnErrorReturnIsMarked(t *testing.T) {
	for _, c := range []withSource{
		{"a wrapped error's return", "branch/if", checks, 5, true},
		{"a bare error's return", "branch/if", checks, 9, true},
		{"a rule in the error's condition", "branch/if", checks, 12, false},
		{"a refusal under another test", "branch/if", checks, 15, false},
		{"a block of two statements", "branch/if", checks, 19, false},
		{"a sentinel in place of the error", "branch/if", checks, 22, false},
		{"an error's return after an else", "branch/if", checks, 27, true},
		{"an error wrapped in words", "branch/if", checks, 30, true},
		{"a sentinel under the %w", "branch/if", checks, 33, false},
		{"a code beside the error", "branch/if", checks, 36, false},
		{"another call beside the error", "branch/if", checks, 39, false},
		{"another call in fmt.Errorf's arguments", "branch/if", checks, 42, false},
		{"an expression mutant on the same line", "expression/remove", checks, 9, false},
		{"an error's return in a switch case", "branch/if", paths, 8, true},
		{"an error's return in a select case", "branch/if", paths, 14, true},
		{"an error's return on several lines", "branch/if", paths, 20, true},
	} {
		if got := escapedIn(t, c).DropsErrorReturn; got != c.drops {
			t.Errorf("%s: DropsErrorReturn = %v, want %v", c.name, got, c.drops)
		}
	}
}

// WHY: the nil check nilaway asks for right after a call's error check is
// a mutant no test can kill (#128): it's left out, but only there.
func TestANilCheckRightAfterTheErrorsIsMarked(t *testing.T) {
	answer := "package a\n\nfunc get(c client) error {\n\tresp, err := c.Do()\n\tif err != nil {\n\t\treturn fmt.Errorf(\"get: %w\", err)\n\t}\n" +
		"\t// WHY: Do answers whenever err is nil.\n\tif resp == nil {\n\t\treturn errors.New(\"no answer\")\n\t}\n\treturn nil\n}\n"
	key := "package a\n\nfunc key(data []byte) error {\n\tblock, _ := pem.Decode(data)\n\tif block == nil {\n\t\treturn ErrNoKey\n\t}\n\treturn nil\n}\n"
	for _, c := range []withSource{
		{"after the call's error check", "branch/if", answer, 10, true},
		{"on another value than the call's", "branch/if", strings.Replace(answer, "resp, err", "body, err", 1), 10, false},
		{"after an error check with a rule in it", "branch/if", strings.Replace(answer, "if err", "if late() || err", 1), 10, false},
		{"with no error check above", "branch/if", key, 6, false},
		{"at a line that holds no return", "branch/if", answer, 9, false},
	} {
		if got := escapedIn(t, c).DropsErrorReturn; got != c.drops {
			t.Errorf("%s: DropsErrorReturn = %v, want %v", c.name, got, c.drops)
		}
	}
}

// WHY: the spec's finding on such a check says how to only pass the
// error on. A check that passes it on, or answers without it, is not one.
func TestAnErrorCheckThatHandsTheErrorBackWithMoreCarriesIt(t *testing.T) {
	verb := "package a\n\nfunc save() error {\n\terr := write()\n\tif err != nil {\n\t\treturn fmt.Errorf(\"save: %v\", err)\n\t}\n\treturn nil\n}\n"
	for src, want := range map[string][]int{checks: {32, 35, 38, 41}, verb: {5}} {
		if got := carriers(t, src); !slices.Equal(got, want) {
			t.Errorf("CarriesErr holds at lines %v, want %v", got, want)
		}
	}
}

func carriers(t *testing.T, src string) []int {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "a.go", src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var lines []int
	ast.Inspect(f, func(n ast.Node) bool {
		if s, ok := n.(*ast.IfStmt); ok && mutesting.CarriesErr(s) {
			lines = append(lines, fset.Position(s.Pos()).Line)
		}
		return true
	})
	return lines
}

func escapedIn(t *testing.T, c withSource) mutesting.Mutant {
	t.Helper()
	var e reportEntry
	e.Mutator.Name, e.Mutator.File, e.Mutator.Line, e.Diff = c.mutator, "a/a.go", c.line, removing(c.src, c.line)
	data, err := json.Marshal(map[string][]reportEntry{"escaped": {e}})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "a"), 0o750); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string][]byte{"report.json": data, "a/a.go": []byte(c.src)} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ms, err := mutesting.Read(dir)
	if err != nil || len(ms) != 1 {
		t.Fatalf("Read = %v, %v", ms, err)
	}
	return ms[0]
}

// WHY: the diff go-mutesting writes when it replaces the line at line:
// three lines of context around it.
func removing(src string, line int) string {
	lines := strings.Split(src, "\n")
	from := max(line-4, 0)
	b := strings.Builder{}
	b.WriteString("--- Original\n+++ New\n@@ -" + strconv.Itoa(from+1) + ",7 +" + strconv.Itoa(from+1) + ",7 @@\n")
	for i, l := range lines[from:min(line+3, len(lines))] {
		if from+i == line-1 {
			b.WriteString("-" + l + "\n+\t\t_ = err\n")
			continue
		}
		b.WriteString(" " + l + "\n")
	}
	return b.String()
}
