package psscriptanalyzer_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/McReaper/rumblestrip-go/internal/platform/psscriptanalyzer"
)

// WHY: git allows any byte but NUL in a file's name, a tab or a line break
// too, and PSScriptAnalyzer's message may hold either. Every finding comes
// back whole, under its own file's name.
func TestAnalyzeReturnsEveryFindingWhateverItsFileIsNamed(t *testing.T) {
	dir := t.TempDir()
	names := []string{"plain.ps1", "with\ttab.ps1", "with\nbreak.ps1"}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("param($Command)\nInvoke-Expression $Command\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := psscriptanalyzer.Analyze(t.Context(), dir, names)
	if err != nil {
		t.Fatal(err)
	}
	var want []psscriptanalyzer.Finding
	for _, name := range names {
		want = append(want, psscriptanalyzer.Finding{File: name, Line: 2, Rule: "PSAvoidUsingInvokeExpression", Message: "Invoke-Expression is used. Please remove Invoke-Expression from script and find other options instead."})
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("findings (-want +got):\n%s", diff)
	}
}

// WHY: the fake pwsh prints what PSScriptAnalyzer's script would, and
// exits 0, so only what it printed can tell a failure. chmod makes it
// executable, as the proofs' fake gh is: gosec holds Go's own file modes
// to 0600.
func fakePwsh(t *testing.T, out string) {
	t.Helper()
	bin := t.TempDir()
	path := filepath.Join(bin, "pwsh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\ncat <<'EOF'\n"+out+"\nEOF\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if msg, err := exec.CommandContext(t.Context(), "chmod", "u+x", path).CombinedOutput(); err != nil {
		t.Fatalf("chmod: %v\n%s", err, msg)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// WHY: a run whose findings can't be read must fail the gate, never pass
// as a script with nothing to say.
func TestAnalyzeFailsWhenItCantReadTheFindings(t *testing.T) {
	for name, out := range map[string]string{
		"no line of findings": "WARNING: the module is old",
		"two lines":           "rumblestrip-findings: []\nrumblestrip-findings: []",
		"broken JSON":         `rumblestrip-findings: [{"file": "a.ps1", "line": 2`,
	} {
		fakePwsh(t, out)
		if fs, err := psscriptanalyzer.Analyze(t.Context(), t.TempDir(), []string{"a.ps1"}); err == nil {
			t.Errorf("%s: Analyze = %v, nil; want an error", name, fs)
		}
	}
}

func TestAnalyzeReadsTheFindingsLineAmongPwshsOwn(t *testing.T) {
	fakePwsh(t, "WARNING: the module is old\nrumblestrip-findings: "+`[{"file": "a.ps1", "line": 2, "rule": "R", "message": "two\nlines"}]`)
	got, err := psscriptanalyzer.Analyze(t.Context(), t.TempDir(), []string{"a.ps1"})
	want := []psscriptanalyzer.Finding{{File: "a.ps1", Line: 2, Rule: "R", Message: "two lines"}}
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("Analyze = %v (-want +got):\n%s", err, diff)
	}
}
