// Package psscriptanalyzer runs PSScriptAnalyzer on PowerShell scripts.
package psscriptanalyzer

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// Version is the PSScriptAnalyzer Rumblestrip's proofs ran with; tools.txt
// names the same.
const Version = "1.25.0"

// Finding is one rule a script breaks.
type Finding struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Rule    string `json:"rule"`
	Message string `json:"message"`
}

// Analyze runs PSScriptAnalyzer on files, paths relative to dir, at
// warning severity and above. It runs in pwsh, or in Windows PowerShell
// where pwsh is absent.
//
// WHY: given no settings, PSScriptAnalyzer reads a
// PSScriptAnalyzerSettings.psd1 beside each script, which could exclude a
// rule: Rumblestrip gives its own.
func Analyze(ctx context.Context, dir string, files []string) ([]Finding, error) {
	shell := "pwsh"
	if _, err := exec.LookPath(shell); err != nil {
		shell = "powershell"
	}
	out, err := run.Command(ctx, dir, shell, "-NoProfile", "-NonInteractive", "-Command", script(files))
	if err != nil {
		return nil, err
	}
	if out.Code != 0 {
		return nil, fmt.Errorf("PSScriptAnalyzer %s: exit %d: %s", Version, out.Code, strings.TrimSpace(string(out.Stderr)))
	}
	return parse(string(out.Stdout))
}

// WHY: the paths come from git and go into single-quoted PowerShell
// strings, where only a quote needs escaping, doubled. pwsh prints its
// warnings on stdout too, so the findings come as JSON, on a line of their
// own after a marker: no finding can be lost in another line's text.
func script(files []string) string {
	quoted := make([]string, 0, len(files))
	for _, f := range files {
		quoted = append(quoted, "'"+strings.ReplaceAll(f, "'", "''")+"'")
	}
	return "$ErrorActionPreference = 'Stop'; Import-Module PSScriptAnalyzer -RequiredVersion " + Version + "; " +
		"$found = @(foreach ($f in @(" + strings.Join(quoted, ",") + ")) { " +
		"Invoke-ScriptAnalyzer -Path $f -Settings @{ Severity = @('Warning', 'Error') } | ForEach-Object { " +
		"[pscustomobject]@{ file = $f; line = $_.Line; rule = $_.RuleName; message = $_.Message } } }); " +
		"'" + marker + "' + (ConvertTo-Json -InputObject $found -Compress)"
}

const marker = "rumblestrip-findings: "

// WHY: a finding is one line of the gate's report, so its message's
// whitespace, a line break say, becomes one space.
func parse(out string) ([]Finding, error) {
	var lines []string
	for line := range strings.Lines(out) {
		if found, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), marker); ok {
			lines = append(lines, found)
		}
	}
	if len(lines) != 1 {
		return nil, fmt.Errorf("PSScriptAnalyzer: %d lines of findings, not 1: %s", len(lines), strings.TrimSpace(out))
	}
	var fs []Finding
	if err := json.Unmarshal([]byte(lines[0]), &fs); err != nil {
		return nil, fmt.Errorf("PSScriptAnalyzer: read its findings: %w", err)
	}
	for i := range fs {
		fs[i].Message = strings.Join(strings.Fields(fs[i].Message), " ")
	}
	return fs, nil
}
