package psscriptanalyzer_test

import (
	"os"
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
