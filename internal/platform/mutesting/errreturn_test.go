package mutesting_test

import (
	"encoding/json"
	"os"
	"path/filepath"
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

func escaped(t *testing.T, mutator, diff string) mutesting.Mutant {
	t.Helper()
	var e reportEntry
	e.Mutator.Name, e.Mutator.File, e.Mutator.Line, e.Diff = mutator, "a/a.go", 3, diff
	data, err := json.Marshal(map[string][]reportEntry{"escaped": {e}})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "report.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	ms, err := mutesting.Read(dir)
	if err != nil || len(ms) != 1 {
		t.Fatalf("Read = %v, %v", ms, err)
	}
	return ms[0]
}

const hunk = "--- Original\n+++ New\n@@ -29,7 +29,7 @@\n \n"

func TestAMutantThatOnlyDropsAnErrorReturnIsMarked(t *testing.T) {
	cases := []struct {
		name    string
		mutator string
		diff    string
		drops   bool
	}{
		{
			"a wrapped error's return", "branch/if",
			hunk + " \tif err := os.MkdirAll(dir, 0o750); err != nil {\n-\t\treturn nil, fmt.Errorf(\"create: %w\", err)\n+\t\t_, _ = fmt.Errorf, err\n \t}\n", true,
		},
		{
			"a bare error's return", "branch/if",
			hunk + " \tif err != nil {\n-\t\treturn err\n+\t\t_ = err\n \t}\n", true,
		},
		{
			"a refusal under another test", "branch/if",
			hunk + " \tif errors.Is(err, fs.ErrExist) {\n-\t\treturn fmt.Errorf(\"note %s already exists\", n.ID)\n+\t\t_, _ = fmt.Errorf, n.ID\n \t}\n", false,
		},
		{
			"a block of two statements", "branch/if",
			hunk + " \tif err != nil {\n-\t\tlog(err)\n-\t\treturn err\n+\t\t_, _ = log, err\n \t}\n", false,
		},
		{
			"an expression mutant on the same line", "expression/remove",
			hunk + " \tif err != nil {\n-\t\treturn err\n+\t\treturn nil\n \t}\n", false,
		},
	}
	for _, c := range cases {
		if got := escaped(t, c.mutator, c.diff).DropsErrorReturn; got != c.drops {
			t.Errorf("%s: DropsErrorReturn = %v, want %v", c.name, got, c.drops)
		}
	}
}

type withSource struct {
	name, diff, src string
	line            int
	drops           bool
}

// WHY: the nil check nilaway asks for right after a call's error check is
// a mutant no test can kill (#128): it's left out, but only there.
func TestANilCheckRightAfterTheErrorsIsMarked(t *testing.T) {
	answer := "package a\n\nfunc get(c client) error {\n\tresp, err := c.Do()\n\tif err != nil {\n\t\treturn fmt.Errorf(\"get: %w\", err)\n\t}\n" +
		"\t// WHY: Do answers whenever err is nil.\n\tif resp == nil {\n\t\treturn errors.New(\"no answer\")\n\t}\n\treturn nil\n}\n"
	nilAnswer := hunk + " \tif resp == nil {\n-\t\treturn errors.New(\"no answer\")\n+\t\t_ = errors.New\n \t}\n"
	key := "package a\n\nfunc key(data []byte) error {\n\tblock, _ := pem.Decode(data)\n\tif block == nil {\n\t\treturn ErrNoKey\n\t}\n\treturn nil\n}\n"
	for _, c := range []withSource{
		{"after the call's error check", nilAnswer, answer, 9, true},
		{"on another value than the call's", nilAnswer, strings.Replace(answer, "resp, err", "body, err", 1), 9, false},
		{"with no error check above", hunk + " \tif block == nil {\n-\t\treturn ErrNoKey\n+\t\t_ = ErrNoKey\n \t}\n", key, 5, false},
		{"at a line the source doesn't hold", nilAnswer, answer, 4, false},
	} {
		if got := escapedIn(t, c).DropsErrorReturn; got != c.drops {
			t.Errorf("%s: DropsErrorReturn = %v, want %v", c.name, got, c.drops)
		}
	}
}

func escapedIn(t *testing.T, c withSource) mutesting.Mutant {
	t.Helper()
	var e reportEntry
	e.Mutator.Name, e.Mutator.File, e.Mutator.Line, e.Diff = "branch/if", "a/a.go", c.line, c.diff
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
