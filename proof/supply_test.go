package proof_test

import (
	"os"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/psscriptanalyzer"
)

const psTool = "psscriptanalyzer/"

func TestPSScriptAnalyzerReportsEveryCase(t *testing.T) {
	proveTool(t, psTool)
}

func TestCheckFailsOnAPowerShellScript(t *testing.T) {
	withZizmor(t)
	dir := changeOf(t, caseNamed(t, "ps-script"))
	out, code := runRumblestrip(t, dir, "check", "--base", "base", "--race=false")
	for _, want := range []string{
		"FAIL psscriptanalyzer\n", "scripts/install.ps1:7: PSAvoidUsingInvokeExpression",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rumblestrip check lacks %q", want)
		}
	}
	if code != 1 {
		t.Errorf("exit %d", code)
	}
	if t.Failed() {
		t.Log(out)
	}
}

// WHY: tools.txt is what CI installs and what the doc names; the versions
// Rumblestrip runs must be those.
func TestRumblestripRunsTheVersionsToolsTxtPins(t *testing.T) {
	parallel(t)
	data, err := os.ReadFile("../tools.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"\nPSScriptAnalyzer " + psscriptanalyzer.Version + "\n"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("tools.txt lacks %q", strings.TrimSpace(want))
		}
	}
}
