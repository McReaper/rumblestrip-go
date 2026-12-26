// Package update says whether a pull request an updates bot opened is its
// dependency update alone: every commit the bot's, and every change a
// module's go.mod or go.sum, the ref of a workflow's line pinning an
// action or Rumblestrip, or Rumblestrip's pin in the Claude Code settings.
// Only that takes CI's short path. Anything else, a commit pushed onto the
// bot's branch say, runs every gate.
package update

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
)

// PullRequest is pull request Number of Repo, owner/name, which Bot opened,
// at Head, the commit the run judges.
type PullRequest struct {
	Repo   string
	Number int
	Bot    string
	Head   string
}

// File is a file a pull request changes, as GitHub lists it. Patch is its
// diff, which GitHub leaves out when it is too large.
type File struct {
	Name   string `json:"filename"`
	Status string `json:"status"`
	Patch  string `json:"patch"`
}

// Commit is a commit of a pull request, as GitHub lists it: the accounts of
// its author and committer, nil for an address no account has, and whether
// GitHub verified its signature.
type Commit struct {
	SHA       string   `json:"sha"`
	Author    *Account `json:"author"`
	Committer *Account `json:"committer"`
	Commit    struct {
		Verification struct {
			Verified bool `json:"verified"`
		} `json:"verification"`
	} `json:"commit"`
}

// Account is a GitHub account, by its login.
type Account struct {
	Login string `json:"login"`
}

// WHY: GitHub lists a hundred at a time, and at most 250 commits and 3,000
// files of a pull request: past that, what isn't the bot's may hide.
const (
	perPage    = 100
	maxCommits = 250
	maxFiles   = 3000
)

// Check reads pr's files, then its commits, through api, and says why they
// are more than its bot's dependency update at pr.Head; "" when they are
// that alone. GitHub lists the branch as it is now, so the commits read
// last must end at pr.Head: a branch moved since the run's commit, or while
// Check read it, is no update.
func Check(ctx context.Context, api ghapi.API, pr PullRequest) (string, error) {
	files, err := list[File](ctx, api, pr.path("files"))
	if err != nil {
		return "", err
	}
	commits, err := list[Commit](ctx, api, pr.path("commits"))
	if err != nil {
		return "", err
	}
	if len(commits) >= maxCommits || len(files) >= maxFiles {
		return fmt.Sprintf("GitHub lists only part of its %d commits and %d files", len(commits), len(files)), nil
	}
	if n := len(commits); n > 0 && commits[n-1].SHA != pr.Head {
		return fmt.Sprintf("its branch is at %s now, not at %s, the commit this run judges", commits[n-1].SHA, pr.Head), nil
	}
	return Why(pr.Bot, commits, files), nil
}

func (pr PullRequest) path(what string) string {
	return fmt.Sprintf("repos/%s/pulls/%d/%s?per_page=%d", pr.Repo, pr.Number, what, perPage)
}

// WHY: the pages are read until one falls short, and an error from GitHub
// stops here, so it never stands for an empty list.
func list[T any](ctx context.Context, api ghapi.API, path string) ([]T, error) {
	var all []T
	for n := 1; len(all) < maxFiles; n++ {
		out, err := api.Call(ctx, ghapi.Request{Method: "GET", Path: fmt.Sprintf("%s&page=%d", path, n)})
		if err != nil {
			return nil, fmt.Errorf("update: %w", err)
		}
		var page []T
		if err := json.Unmarshal(out, &page); err != nil {
			return nil, fmt.Errorf("update: read %s: %w", path, err)
		}
		all = append(all, page...)
		if len(page) < perPage {
			break
		}
	}
	return all, nil
}

// Why says why the commits and files of a pull request bot opened are more
// than its dependency update; "" when they are that alone.
func Why(bot string, commits []Commit, files []File) string {
	if len(commits) == 0 {
		return "it has no commit"
	}
	for _, c := range commits {
		if !c.by(bot) {
			return fmt.Sprintf("commit %s isn't %s's, signed", c.SHA, bot)
		}
	}
	if len(files) == 0 {
		return "it changes no file"
	}
	for _, f := range files {
		if why := f.why(); why != "" {
			return why
		}
	}
	return ""
}

// WHY: anyone can write a bot's address in a commit, so only a signature
// GitHub verified makes it the bot's. GitHub signs what it commits for a
// bot, Dependabot's commits and those a bot makes through its API, as its
// own web-flow account.
func (c Commit) by(bot string) bool {
	committer := login(c.Committer)
	return bot != "" && c.Commit.Verification.Verified && login(c.Author) == bot && (committer == bot || committer == "web-flow")
}

func login(a *Account) string {
	if a == nil {
		return ""
	}
	return a.Login
}

// WHY: an update lands in the go.mod and go.sum of a module there is, any
// of the repository's, in a workflow there is, on its pins alone, or in
// the Claude Code settings there are, on Rumblestrip's pin alone.
func (f File) why() string {
	base := path.Base(f.Name)
	switch {
	case f.Status != "modified":
	case base == "go.mod" || base == "go.sum":
		return ""
	case path.Dir(f.Name) == ".github/workflows" && (path.Ext(f.Name) == ".yml" || path.Ext(f.Name) == ".yaml"):
		return f.pinsOnly(samePin)
	case f.Name == ".claude/settings.json":
		return f.pinsOnly(samePluginPin)
	}
	return fmt.Sprintf("%s (%s) is neither a module's go.mod or go.sum, a workflow, nor the Claude Code settings", f.Name, f.Status)
}

func (f File) pinsOnly(same func(after, was, is string) bool) string {
	if f.Patch == "" {
		return f.Name + ": GitHub gives no diff of it"
	}
	d := diff{same: same}
	for line := range strings.Lines(f.Patch) {
		// WHY: a workflow written on Windows ends its lines with \r\n.
		if line = strings.TrimRight(line, "\r\n"); !d.read(line) {
			return fmt.Sprintf("%s: %q changes more than the ref of a pin", f.Name, line)
		}
	}
	if len(d.out) > 0 {
		return fmt.Sprintf("%s: %q goes with nothing in its place", f.Name, d.out[0].line)
	}
	return ""
}

// WHY: a pin is a uses line: the action, or Rumblestrip's workflow, then
// its ref, then the version the ref is, as a comment.
var pin = regexp.MustCompile(`^(\s*(?:- +)?uses: +)([^@\s]+)@[^\s#]+(?: +#.*)?$`)

func samePin(_, was, is string) bool {
	w, i := pin.FindStringSubmatch(was), pin.FindStringSubmatch(is)
	return w != nil && i != nil && w[1] == i[1] && w[2] == i[2]
}

// WHY: Rumblestrip's pin in the Claude Code settings, as rumblestrip init
// writes it: the commit the plugin's marketplace is at, and the release
// the agent's commits name, which Renovate moves it by. A release is a
// version alone, so no setting passes for one.
var (
	pluginRef = regexp.MustCompile(`"repo": "McReaper/rumblestrip-go", "ref": "[0-9a-f]{40}"`)
	builtWith = regexp.MustCompile(`Built-with: Rumblestrip v\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)? <`)
	entryKey  = regexp.MustCompile(`^\s*"rumblestrip-go": \{$`)
)

// WHY: each pin the line takes out must come back in its place, at
// another ref: a NUL, which no line of a diff GitHub gives holds, marks it.
// A ref moves only in Rumblestrip's own marketplace entry, the line after
// its key, not in another marketplace from the same repository.
func samePluginPin(after, was, is string) bool {
	if pluginRef.MatchString(was) && !entryKey.MatchString(after) {
		return false
	}
	return strings.Contains(unpinned(was), "\x00") && unpinned(was) == unpinned(is)
}

func unpinned(line string) string {
	return builtWith.ReplaceAllLiteralString(pluginRef.ReplaceAllLiteralString(line, "\x00ref"), "\x00release")
}

// WHY: in a diff, the lines a change takes out come before those it puts
// in their place. A pin's update takes out a pin and puts back the same
// one at another ref, right after: any other line is more than that. Each
// line taken out keeps the line of the file it came after.
type diff struct {
	out  []taken
	last string
	same func(after, was, is string) bool
}

type taken struct{ line, after string }

func (d *diff) read(line string) bool {
	switch {
	case strings.HasPrefix(line, "-"):
		d.out = append(d.out, taken{line[1:], d.last})
		d.last = line[1:]
		return true
	case strings.HasPrefix(line, "+"):
		return d.putBack(line[1:])
	case strings.HasPrefix(line, `\`):
		// WHY: "\ No newline at end of file" says nothing of the change.
		return true
	case strings.HasPrefix(line, "@@"):
		d.last = ""
	default:
		d.last = strings.TrimPrefix(line, " ")
	}
	return len(d.out) == 0
}

func (d *diff) putBack(line string) bool {
	if len(d.out) == 0 {
		return false
	}
	was := d.out[0]
	d.out = d.out[1:]
	return d.same(was.after, was.line, line)
}
