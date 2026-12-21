// Package goarchlint runs go-arch-lint on a module with Rumblestrip's layout
// and reads its report.
package goarchlint

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/lint"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// Import is one import the layout forbids: the component of the file that
// makes it, the file, relative to the module and slash-separated, the line,
// and the path it imports.
type Import struct {
	Component string
	File      string
	Line      int
	Path      string
}

// Report is what go-arch-lint found in a module: the module's path, the
// imports the layout forbids, and the Go files no component holds.
type Report struct {
	Module  string
	Imports []Import
	Outside []string
}

// WHY: go-arch-lint prints at most this many warnings, and says how many it
// left out; Check refuses to report a part as the whole.
const maxWarnings = 32768

// WHY: a component whose directories an app doesn't have, an app without
// pkg/ say, is a warning about the config, not about the code.
const missingComponent = "not found directories for "

type output struct {
	Type    string  `json:"Type"`
	Payload payload `json:"Payload"`
}

type payload struct {
	ExecutionWarnings []struct {
		Text string `json:"Text"`
	} `json:"ExecutionWarnings"`
	ArchWarningsDeps []struct {
		ComponentName      string `json:"ComponentName"`
		FileRelativePath   string `json:"FileRelativePath"`
		ResolvedImportName string `json:"ResolvedImportName"`
		Reference          struct {
			Line int `json:"Line"`
		} `json:"Reference"`
	} `json:"ArchWarningsDeps"`
	ArchWarningsNotMatched []struct {
		FileRelativePath string `json:"FileRelativePath"`
	} `json:"ArchWarningsNotMatched"`
	OmittedCount int    `json:"OmittedCount"`
	ModuleName   string `json:"ModuleName"`
}

// Check runs go-arch-lint on the module at dir, its tests aside.
//
// WHY: Rumblestrip's config goes with every run; without --arch-file
// go-arch-lint reads the module's own .go-arch-lint.yml, which an agent
// could loosen.
func Check(ctx context.Context, dir string) (r Report, err error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Report{}, fmt.Errorf("go-arch-lint: %w", err)
	}
	config, err := writeConfig()
	if err != nil {
		return Report{}, err
	}
	defer func() { err = errors.Join(err, os.Remove(config)) }()
	out, err := run.Command(ctx, abs, "go-arch-lint", "check", "--project-path", abs, "--arch-file", config,
		"--max-warnings", strconv.Itoa(maxWarnings), "--json")
	if err != nil {
		return Report{}, err
	}
	var o output
	if json.Unmarshal(out.Stdout, &o) != nil || o.Type != "models.Check" || (out.Code != 0 && out.Code != 1) {
		return Report{}, fmt.Errorf("go-arch-lint: exit %d: %s", out.Code, strings.TrimSpace(string(out.Stderr)))
	}
	return report(o.Payload)
}

func report(p payload) (Report, error) {
	var problems []string
	for _, w := range p.ExecutionWarnings {
		if !strings.HasPrefix(w.Text, missingComponent) {
			problems = append(problems, w.Text)
		}
	}
	if p.OmittedCount > 0 {
		problems = append(problems, fmt.Sprintf("%d warnings left out", p.OmittedCount))
	}
	if len(problems) > 0 {
		return Report{}, fmt.Errorf("go-arch-lint: %s", strings.Join(problems, "; "))
	}
	r := Report{Module: p.ModuleName}
	for _, w := range p.ArchWarningsDeps {
		r.Imports = append(r.Imports, Import{w.ComponentName, relative(w.FileRelativePath), w.Reference.Line, w.ResolvedImportName})
	}
	for _, w := range p.ArchWarningsNotMatched {
		r.Outside = append(r.Outside, relative(w.FileRelativePath))
	}
	slices.Sort(r.Outside)
	return r, nil
}

// WHY: go-arch-lint starts a path relative to the module with a slash.
func relative(path string) string {
	return strings.TrimPrefix(filepath.ToSlash(path), "/")
}

func writeConfig() (string, error) {
	f, err := os.CreateTemp("", "rumblestrip-go-arch-lint-*.yml")
	if err != nil {
		return "", fmt.Errorf("write the go-arch-lint config: %w", err)
	}
	_, werr := f.Write(lint.Arch)
	if err := errors.Join(werr, f.Close()); err != nil {
		return "", fmt.Errorf("write the go-arch-lint config: %w", err)
	}
	return f.Name(), nil
}
