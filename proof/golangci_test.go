package proof_test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const golangciTool = "golangci/"

type golangciReport struct {
	Report struct {
		Linters []struct {
			Name    string `json:"Name"`
			Enabled bool   `json:"Enabled"`
		} `json:"Linters"`
	} `json:"Report"`
}

// WHY: golangci-lint's report lists the linters Rumblestrip's config
// enables; their findings come from the gates.
func enabledLinters(t *testing.T) []string {
	t.Helper()
	config, err := filepath.Abs("../internal/lint/golangci.yml")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "golangci-lint", "run", "--config", config,
		"--output.json.path", "stdout", "--output.text.path", "stderr", "--show-stats=false", "./...")
	cmd.Dir = cleanDir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=readonly")
	out, err := cmd.Output()
	if err != nil && exitCode(err) != 1 {
		t.Fatalf("golangci-lint: %v\n%s", err, stderrOf(err))
	}
	var r golangciReport
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatalf("golangci-lint: %v\n%s", err, out)
	}
	var names []string
	for _, l := range r.Report.Linters {
		if l.Enabled {
			names = append(names, l.Name)
		}
	}
	return names
}

func stderrOf(err error) string {
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return string(exit.Stderr)
	}
	return ""
}

func exitCode(err error) int {
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return exit.ExitCode()
	}
	return -1
}

func TestGolangciFindsNothingInTheCleanTrial(t *testing.T) {
	check(t, wantsOf(golangciTool), findingsOf(t, golangciTool, changeOf(t)))
}

func TestGolangciReportsEveryCase(t *testing.T) {
	proveTool(t, golangciTool)
}

func TestEveryEnabledLinterHasACase(t *testing.T) {
	proven := map[string]bool{}
	for _, c := range loadCases(t) {
		for _, w := range c.wants {
			proven[strings.TrimPrefix(w.tool, golangciTool)] = true
		}
	}
	for _, l := range enabledLinters(t) {
		if !proven[l] && l != "typecheck" {
			t.Errorf("linter %s is enabled but no case under proof/cases proves it fires", l)
		}
	}
}
