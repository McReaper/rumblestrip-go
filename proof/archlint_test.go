package proof_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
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

// WHY: an app need not have every part of the layout, and go-arch-lint
// once checked nothing at all when one was missing. An app with no pkg/, no
// domain, no infra and no slice passes clean, and its platform importing a
// module still fails.
func TestArchitectureJudgesAnAppWithoutEveryPart(t *testing.T) {
	small := map[string]string{
		"go.mod":                "module example.com/small\n\ngo 1.26.0\n",
		"cmd/small/main.go":     "package main\n\nimport \"example.com/small/internal/notes\"\n\nfunc main() { notes.Run() }\n",
		"internal/notes/run.go": "package notes\n\n// Run does nothing.\nfunc Run() {}\n",
	}
	if r := archGate(t, smallApp(t, small)); r.Failed() {
		t.Errorf("a small app fails the layout: %v", r.Findings)
	}
	small["internal/platform/clock/clock.go"] = "package clock\n\nimport \"example.com/small/internal/notes\"\n\nvar _ = notes.Run\n"
	r := archGate(t, smallApp(t, small))
	if len(r.Findings) != 1 || !strings.Contains(r.Findings[0], "internal/platform/clock/clock.go:3: platform-import: E1: the platform imports module example.com/small/internal/notes") {
		t.Errorf("a small app's platform importing a module: %v, want its platform-import alone", r.Findings)
	}
}

// WHY: a function written once per target system is one function of the
// program, and a program under another holds wiring of its own: the cap
// counts each program's functions once.
func TestArchitectureCountsEachProgramsFunctionsOnce(t *testing.T) {
	small := map[string]string{
		"go.mod":                    "module example.com/small\n\ngo 1.26.0\n",
		"cmd/small/main.go":         "package main\n\nfunc main() { a(); b(); c(); d(); stop() }\n\nfunc a() {}\n\nfunc b() {}\n\nfunc c() {}\n\nfunc d() {}\n",
		"cmd/small/stop_linux.go":   "package main\n\nfunc stop() {}\n",
		"cmd/small/stop_windows.go": "package main\n\nfunc stop() {}\n",
		"cmd/small/tool/main.go":    "package main\n\nfunc main() { a() }\n\nfunc a() {}\n",
	}
	if r := archGate(t, smallApp(t, small)); r.Failed() {
		t.Errorf("six functions, one of them per system, fail the layout: %v", r.Findings)
	}
	small["cmd/small/more.go"] = "package main\n\nfunc e() {}\n"
	r := archGate(t, smallApp(t, small))
	if len(r.Findings) != 1 || !strings.HasPrefix(r.Findings[0], "cmd/small/more.go:3: cmd-functions: E7: package main in cmd/small declares 7 functions, more than 6") {
		t.Errorf("a seventh function: %v, want its cmd-functions alone, on it", r.Findings)
	}
}

func smallApp(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for file, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}
