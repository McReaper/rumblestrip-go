// Package git runs git commands in a repository.
package git

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// ErrOptionLikeRef is returned for a ref git would read as an option.
var ErrOptionLikeRef = errors.New("a ref may not start with '-'")

// Run runs git with args in dir and returns its standard output.
func Run(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := run.Command(ctx, dir, append([]string{"git"}, args...)...)
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	if out.Code != 0 {
		return "", fmt.Errorf("git %s: exit status %d: %s", strings.Join(args, " "), out.Code, strings.TrimSpace(string(out.Stderr)))
	}
	return string(out.Stdout), nil
}

// Diff runs git diff with args in dir and returns its standard output,
// alike whatever the repository holds: every file compared as text, with
// no external diff and no text conversion, uncolored, and a name with a
// non-ASCII letter left unquoted. Read its patch with ParsePatch: --numstat
// ignores --text, and still prints "-" for a file marked binary.
//
// WHY: a committed .gitattributes line like "*.go -diff" makes git print
// "Binary files differ" for every Go file, and git quotes a non-ASCII name
// by default: a check reading either would miss the lines it judges.
func Diff(ctx context.Context, dir string, args ...string) (string, error) {
	return Run(ctx, dir, append([]string{
		"-c", "core.quotePath=false", "diff", "--text", "--no-ext-diff", "--no-textconv", "--no-color",
	}, args...)...)
}

// NoAttributes is the environment variable that keeps git from reading the
// repository's .gitattributes files, for a tool that runs git itself.
//
// WHY: GIT_ATTR_SOURCE has git read them from a tree instead, here the
// empty one, by its SHA-1 name: GitHub hosts SHA-1 repositories only.
const NoAttributes = "GIT_ATTR_SOURCE=4b825dc642cb6eb9a060e54bf8d69288fbee4904"

var githubRemote = regexp.MustCompile(`github\.com[:/]([^/]+/[^/]+?)(?:\.git)?/?$`)

// OriginRepo returns the "owner/name" of the GitHub repository the origin
// remote of the repository at dir names.
func OriginRepo(ctx context.Context, dir string) (string, error) {
	url, err := Run(ctx, dir, "remote", "get-url", "origin")
	if err != nil {
		return "", err
	}
	m := githubRemote.FindStringSubmatch(strings.TrimSpace(url))
	if m == nil {
		return "", fmt.Errorf("origin is %s, not a GitHub repository", strings.TrimSpace(url))
	}
	return m[1], nil
}

var headRef = regexp.MustCompile(`(?m)^ref: refs/heads/(\S+)\tHEAD$`)

// DefaultBranch returns origin's default branch, as its remote-tracking
// ref names it, origin/main say: from origin/HEAD, else from origin.
func DefaultBranch(ctx context.Context, dir string) (string, error) {
	if out, err := Run(ctx, dir, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"); err == nil {
		return strings.TrimSpace(out), nil
	}
	out, err := Run(ctx, dir, "ls-remote", "--symref", "origin", "HEAD")
	if err != nil {
		return "", err
	}
	m := headRef.FindStringSubmatch(out)
	if m == nil {
		return "", errors.New("origin names no default branch")
	}
	return "origin/" + m[1], nil
}

// Base returns base or, base empty, the branch a change in the repository
// at dir goes into: origin's default branch, as DefaultBranch names it.
//
// WHY: a clone that can't tell origin's default branch, offline with no
// origin/HEAD, still has main, GitHub's default, to try.
func Base(ctx context.Context, dir, base string) string {
	if base != "" {
		return base
	}
	branch, err := DefaultBranch(ctx, dir)
	if err != nil {
		return "origin/main"
	}
	return branch
}

// Toplevel returns the root of the working tree dir is in.
func Toplevel(ctx context.Context, dir string) (string, error) {
	out, err := Run(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// CheckRef refuses a ref that git would take for an option.
func CheckRef(ref string) error {
	if strings.HasPrefix(ref, "-") {
		return fmt.Errorf("%q: %w", ref, ErrOptionLikeRef)
	}
	return nil
}
