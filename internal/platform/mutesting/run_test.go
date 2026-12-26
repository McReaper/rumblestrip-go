package mutesting_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/mutesting"
)

const fakeMutesting = `package main

import (
	"os"
	"strconv"
	"strings"
)

func main() {
	code, err := strconv.Atoi(os.Getenv("FAKE_EXIT"))
	if err != nil {
		code = 9
	}
	if err := os.WriteFile(os.Getenv("FAKE_ARGV"), []byte(strings.Join(os.Args[1:], " ")), 0o600); err != nil {
		code = 9
	}
	if err := os.WriteFile("report.json", []byte("{}"), 0o600); err != nil {
		code = 9
	}
	os.Exit(code)
}
`

var execTimeout = regexp.MustCompile(`^--exec-timeout=(\d+) \./a$`)

// WHY: the gate trusts go-mutesting's exit code, and its timeout decides
// what counts as a kill. A fake go-mutesting on the PATH records what Run
// passes it, writes a report with no mutant, a perfect score, and exits as
// it is told.
func TestRunPassesATimeoutFromTheFirstRunAndFailsOnAnyExitButZero(t *testing.T) {
	argv := filepath.Join(t.TempDir(), "argv")
	t.Setenv("PATH", buildFake(t)+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_ARGV", argv)
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"go.mod":      "module example.com/slow\n\ngo 1.25\n",
		"a/a.go":      "package a\n\nfunc One() int { return 1 }\n",
		"a/a_test.go": "package a\n\nimport (\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestOne(t *testing.T) {\n\ttime.Sleep(time.Second)\n\tif One() != 1 {\n\t\tt.Error(\"One\")\n\t}\n}\n",
	})
	for _, code := range []string{"1", "2"} {
		t.Setenv("FAKE_EXIT", code)
		if _, err := mutesting.Run(t.Context(), dir, []string{"./a"}); err == nil {
			t.Errorf("go-mutesting exits %s: no error", code)
		}
	}
	m := execTimeout.FindStringSubmatch(readFile(t, argv))
	if m == nil {
		t.Fatalf("go-mutesting's arguments: %q, want --exec-timeout=<seconds> ./a", readFile(t, argv))
	}
	// WHY: 10 s, plus twice the second the package's test takes.
	if seconds, err := strconv.Atoi(m[1]); err != nil || seconds < 12 {
		t.Errorf("--exec-timeout=%s, want at least 12", m[1])
	}
}

func buildFake(t *testing.T) string {
	t.Helper()
	src, bin := t.TempDir(), t.TempDir()
	writeTree(t, src, map[string]string{"go.mod": "module fake\n\ngo 1.25\n", "main.go": fakeMutesting})
	name := "go-mutesting"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", filepath.Join(bin, name), ".")
	cmd.Dir = src
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build the fake go-mutesting: %v\n%s", err, out)
	}
	return bin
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

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
