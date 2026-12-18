package proof_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// WHY: a tool cases name proves a rule only where an app runs it: in a
// gate of rumblestrip check or a job of its CI, which installs the tool
// unless Go and rumblestrip are enough. And only on a system where the
// proof can run it.
type caseTool struct {
	gate     string
	installs string
	here     bool
}

const apidiffPin = "golang.org/x/exp/cmd/apidiff"

func caseTools() map[string]caseTool {
	tools := map[string]caseTool{
		golangciTool: {"golangci-lint-linux", "github.com/golangci/golangci-lint/v2/cmd/golangci-lint", true},
		vetTool:      {"rumblestrip-vet-linux", "", true},
		guardTool:    {"guard", apidiffPin, true},
		reviewTool:   {"review", apidiffPin, true},
		psTool:       {"psscriptanalyzer", "PSScriptAnalyzer", true},
		archTool:     {"archtest", "", true},
		sweepTool:    {"sweep", "", true},
		docsTool:     {"docs", "", true},
		"mutesting/": {"mutate", "github.com/avito-tech/go-mutesting/cmd/go-mutesting", true},
		"apidiff/":   {"guard", apidiffPin, true},
		testTool:     {"go-test", "", true},
		specTool:     {"spec", "", true},
		"race/":      {"go-test", "", raceRunner},
	}
	for _, tl := range standalone {
		tools[tl.prefix] = tl.where
	}
	return tools
}

// WHY: a case whose tool has no runner would have its findings silently
// unchecked; every tool a want.txt names must have one on this system.
func TestEveryCaseToolHasARunner(t *testing.T) {
	tools := caseTools()
	for _, c := range loadCases(t) {
		for _, w := range c.wants {
			prefix, _, _ := strings.Cut(w.tool, "/")
			if tl, known := tools[prefix+"/"]; !known || (!tl.here && prefix != "race") {
				t.Errorf("case %s: no runner proves %s", c.name, w.tool)
			}
		}
	}
	if !raceRunner {
		t.Log("the race detector's cases are proven on Linux CI only")
	}
}

// WHY: a case proves a rule only if an app runs the tool that reports it.
// A tool the proof runs and no gate does proves nothing about an app.
func TestEveryCaseToolRunsInAnAppsCI(t *testing.T) {
	data, err := os.ReadFile(checkWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	jobs := map[string]bool{"review": strings.Contains(string(data), "\n  review:\n")}
	for _, m := range regexp.MustCompile(`(?m)^          - \{ id: ([a-z0-9-]+),`).FindAllStringSubmatch(string(data), -1) {
		jobs[m[1]] = true
	}
	for prefix, tl := range caseTools() {
		if !jobs[tl.gate] {
			t.Errorf("%s: no job of rumblestrip-check.yml runs %s", prefix, tl.gate)
		}
	}
}

// WHY: each gate's job installs only its own tool. A tool its job doesn't
// install fails that gate in every app, as "could not run". The job's
// install step runs with fake installers, which log what it installs.
func TestEachCaseToolsJobInstallsIt(t *testing.T) {
	pins := pinnedTools(t)
	fakes := fakeInstallers(t)
	for prefix, tl := range caseTools() {
		if tl.installs == "" {
			continue
		}
		version, ok := pins[tl.installs]
		if !ok {
			t.Errorf("%s: tools.txt pins no %s", prefix, tl.installs)
			continue
		}
		if log := installLog(t, fakes, tl.gate); !installs(log, tl.installs, version) {
			t.Errorf("%s: the %s job doesn't install %s %s; it ran:\n%s", prefix, tl.gate, tl.installs, version, log)
		}
	}
}

// WHY: tools.txt pins a Go tool as module@version and any other as name
// version.
func pinnedTools(t *testing.T) map[string]string {
	t.Helper()
	data, err := os.ReadFile("../tools.txt")
	if err != nil {
		t.Fatal(err)
	}
	pins := map[string]string{}
	for l := range strings.Lines(string(data)) {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		name, version, ok := strings.Cut(l, "@")
		if !ok {
			name, version, _ = strings.Cut(l, " ")
		}
		pins[name] = version
	}
	return pins
}

// WHY: the step reads tools.txt from Rumblestrip's module, which jq names:
// here, this repository.
func fakeInstallers(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	fakes := map[string]string{"jq": "cat >/dev/null\necho '" + filepath.ToSlash(root) + "'"}
	for _, name := range []string{"go", "python3", "pwsh", "curl", "sha256sum", "tar", "sudo"} {
		fakes[name] = `echo "` + name + ` $*" >> "$LOG"`
	}
	for name, body := range fakes {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		runIn(t, place{dir: dir}, "chmod", "+x", name)
	}
	return dir
}

func installLog(t *testing.T, fakes, gate string) string {
	t.Helper()
	step := "Install Rumblestrip and the tool of this gate"
	if gate == "review" {
		step = "Install Rumblestrip and apidiff"
	}
	script := `PATH="$FAKES:$PATH"` + "\n" + stepRun(t, checkWorkflow, step)
	dir := t.TempDir()
	out, code, log := runStep(t, script, "FAKES="+filepath.ToSlash(fakes), "GATE="+gate, "RUMBLESTRIP_VERSION=v0.0.0",
		"GITHUB_PATH="+filepath.Join(dir, "path"), "GITHUB_OUTPUT="+filepath.Join(dir, "output"))
	if code != 0 {
		t.Fatalf("the %s job's install step: exit %d\n%s", gate, code, out)
	}
	return log
}

func installs(log, name, version string) bool {
	for l := range strings.Lines(log) {
		if strings.Contains(l, name) && strings.Contains(l, version) {
			return true
		}
	}
	return false
}
