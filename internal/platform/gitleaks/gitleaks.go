// Package gitleaks runs gitleaks on a git repository with Rumblestrip's config
// and reads its report.
package gitleaks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/lint"
	"github.com/McReaper/rumblestrip-go/internal/platform/files"
	"github.com/McReaper/rumblestrip-go/internal/platform/git"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// Leak is one secret gitleaks found.
type Leak struct {
	Rule        string `json:"RuleID"`
	Description string `json:"Description"`
	File        string `json:"File"`
	Line        int    `json:"StartLine"`
}

// Scan runs gitleaks git on the repository at dir, with scope's options
// (--log-opts=<range>, --pre-commit, --staged), and returns what it found.
//
// WHY: Rumblestrip's config goes with every scan; without --config gitleaks
// reads the repository's own .gitleaks.toml, which could allow a secret,
// and a comment on a secret's line allows it unless gitleaks is told not
// to. It still reads a .gitleaksignore at the root, which no flag turns
// off: the guard holds that file for the owner. The git gitleaks runs
// reads no .gitattributes: a line like "*.go -diff" in one would print a
// Go file as "Binary files differ", unscanned.
func Scan(ctx context.Context, dir string, scope ...string) (leaks []Leak, err error) {
	config, err := files.WriteTemp("rumblestrip-gitleaks-*.toml", lint.Gitleaks)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, os.Remove(config)) }()
	argv := append([]string{"gitleaks", "git", "--no-banner", "--redact", "--config", config, "--ignore-gitleaks-allow", "-f", "json", "-r", "-"}, scope...)
	out, err := run.Run(ctx, run.Cmd{Dir: dir, Env: []string{git.NoAttributes}, Argv: append(argv, ".")})
	if err != nil {
		return nil, err
	}
	if out.Code != 0 && out.Code != 1 {
		return nil, fmt.Errorf("gitleaks: exit %d: %s", out.Code, strings.TrimSpace(string(out.Stderr)))
	}
	if err := json.Unmarshal(out.Stdout, &leaks); err != nil {
		return nil, fmt.Errorf("decode gitleaks' report: %w", err)
	}
	return leaks, nil
}
