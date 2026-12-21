package proof_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	rscheck "github.com/McReaper/rumblestrip-go/internal/check"
)

const archTool = "go-arch-lint/"

var archLine = regexp.MustCompile(`^([^:]+):(\d+): ([a-z-]+): (.*)$`)

func archFindings(t *testing.T, dir string) []finding {
	t.Helper()
	var findings []finding
	for _, l := range archGate(t, dir).Findings {
		m := archLine.FindStringSubmatch(l)
		if m == nil {
			t.Fatalf("go-arch-lint: a finding without a file, a line and a rule: %s", l)
		}
		findings = append(findings, finding{tool: archTool + m[3], file: m[1], line: atoi(t, m[2]), text: m[4]})
	}
	return findings
}

func archGate(t *testing.T, dir string) rscheck.Result {
	t.Helper()
	results, err := rscheck.Run(t.Context(), rscheck.Options{Dir: dir, Only: []string{"go-arch-lint"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Err != nil {
		t.Fatalf("go-arch-lint: %+v", results)
	}
	return results[0]
}

func TestArchitectureFindsNothingInTheCleanTrial(t *testing.T) {
	check(t, wantsOf(archTool), archFindings(t, cleanDir))
}

func TestArchitectureReportsEveryCase(t *testing.T) {
	proveCases(t, archTool, archFindings)
}

// WHY: an app need not have every part of the layout. One without pkg/ or
// internal/platform/ is laid out as well as the template.
func TestArchitectureAcceptsAnAppWithoutEveryPart(t *testing.T) {
	dir := t.TempDir()
	for file, content := range map[string]string{
		"go.mod":                "module example.com/small\n\ngo 1.26.0\n",
		"cmd/small/main.go":     "package main\n\nimport \"example.com/small/internal/notes\"\n\nfunc main() { notes.Run() }\n",
		"internal/notes/run.go": "package notes\n\n// Run does nothing.\nfunc Run() {}\n",
	} {
		path := filepath.Join(dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if r := archGate(t, dir); r.Failed() {
		t.Errorf("a small app fails the layout: %v", r.Findings)
	}
}
