// Package initrepo sets a repository up for Rumblestrip. It writes the few files
// the repository keeps: the CI that calls the merge check, the code owners
// of the harness, the Renovate that moves Rumblestrip's pin and the
// dependencies, and the Claude Code settings that turn Rumblestrip's plugin
// on, at the CI's pin. Everything else (the checks, the rules, the skills,
// the hooks) stays in Rumblestrip, at the version the CI pins. As the
// owner, it also applies the GitHub settings that make the merge check the
// arbiter, gives the repository its Apps' secrets, and creates the agent's
// GitHub App.
package initrepo

import (
	"bytes"
	"cmp"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"text/template"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/pin"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapp"
)

//go:embed files
var files embed.FS

// Version is the Rumblestrip release a repository pins: its tag, and the commit
// the tag names, which the CI pins by.
type Version = pin.Version

// Options say what the files name: the Rumblestrip version, the owner's login,
// the owner's address the agent's commits name them co-author by, the
// login of the updates App's bot, <slug>[bot], whose pull requests the
// merge check takes as updates, the Client ID of the App the agent acts
// as, when there is one, and the default branch, which the settings deny
// a force push to: main when empty.
type Options struct {
	Version    Version
	Owner      string
	OwnerEmail string
	UpdatesBot string
	ClientID   string
	Branch     string
}

// File is one file of the repository: its path from the root, its content.
type File struct {
	Path    string
	Content []byte
}

// Files returns the files a repository keeps for Rumblestrip, for o.
func Files(o Options) ([]File, error) {
	if o.Owner == "" || o.OwnerEmail == "" || len(o.Version.Commit) != 40 {
		return nil, errors.New("rumblestrip init needs the owner's login and address and Rumblestrip's full commit id")
	}
	if !botLogin.MatchString(o.UpdatesBot) {
		return nil, fmt.Errorf("rumblestrip init: %q is no App's bot (<slug>[bot]): it needs the updates App's", o.UpdatesBot)
	}
	if !branchName.MatchString(cmp.Or(o.Branch, "main")) {
		return nil, fmt.Errorf("rumblestrip init: the default branch %q can't be written in a deny rule: name it with letters, digits, ., _, - and /", o.Branch)
	}
	out, err := renderAll(o, append(workflowFiles(),
		file{".github/CODEOWNERS", "CODEOWNERS"},
		file{RenovateFile, "renovate.json"},
		file{SettingsFile, "settings.json"},
	))
	if err != nil || o.ClientID == "" {
		return out, err
	}
	app, err := ghapp.RepoAppFile(o.ClientID)
	if err != nil {
		return nil, fmt.Errorf("rumblestrip init: %w", err)
	}
	return append(out, File{ghapp.RepoFile, app}), nil
}

type file struct{ path, from string }

// WHY: the workflows are the files an app's check keeps in step with its
// Rumblestrip version, through WorkflowsFor.
func workflowFiles() []file {
	return []file{
		{".github/workflows/rumblestrip.yml", "rumblestrip.yml"},
		{".github/workflows/rumblestrip-approval.yml", "rumblestrip-approval.yml"},
		{".github/workflows/rumblestrip-renovate.yml", "rumblestrip-renovate.yml"},
	}
}

type templateData struct {
	Version
	Owner      string
	OwnerEmail string
	UpdatesBot string
	Branch     string
	Harness    []string
	Free       []string
}

func renderAll(o Options, fs []file) ([]File, error) {
	data := templateData{o.Version, o.Owner, o.OwnerEmail, o.UpdatesBot, cmp.Or(o.Branch, "main"), codeOwned(), codeFree()}
	var out []File
	for _, f := range fs {
		content, err := render(f.from, data)
		if err != nil {
			return nil, err
		}
		out = append(out, File{f.path, content})
	}
	return out, nil
}

// WHY: CODEOWNERS names the guard's harness, so GitHub and Rumblestrip's checks
// hold the same paths. A pattern starting with / matches from the root, and
// one starting with **/ in any directory.
func codeOwned() []string {
	var out []string
	for _, h := range guard.Harness() {
		if !strings.HasPrefix(h, "**/") {
			h = "/" + h
		}
		out = append(out, h)
	}
	return out
}

// WHY: the last pattern that matches a file names its owners, so a free
// file, listed after the harness without an owner, needs none.
func codeFree() []string {
	var out []string
	for _, f := range guard.Free() {
		out = append(out, "/"+f)
	}
	return out
}

func render(name string, data any) ([]byte, error) {
	text, err := files.ReadFile("files/" + name)
	if err != nil {
		return nil, fmt.Errorf("rumblestrip init: %w", err)
	}
	t, err := template.New(name).Option("missingkey=error").Parse(string(text))
	if err != nil {
		return nil, fmt.Errorf("rumblestrip init: %s: %w", name, err)
	}
	var b bytes.Buffer
	if err := t.Execute(&b, data); err != nil {
		return nil, fmt.Errorf("rumblestrip init: %s: %w", name, err)
	}
	return b.Bytes(), nil
}

// Report says what Write did with each file: written, already there as the
// rumblestrip writes it, there with an older pin, which it moves to its
// own, there without what Rumblestrip needs in it, which it adds, or there
// with other content, which it keeps; the callers and the settings it
// leaves as they are, or doesn't write, and why; and the files it removed,
// which Rumblestrip no longer has a repository keep.
type Report struct {
	Written, Same, Repinned, Updated, Kept, Removed []string
	Held                                            []string
	HeldBy                                          string
}

// Write writes each file into the repository at dir, unless it is there,
// and removes the files Rumblestrip no longer has it keep.
//
// WHY: a file the repository already has may hold the owner's own changes
// (a second code owner): rumblestrip init lists it rather than overwriting it, and
// the owner decides. Callers that differ by an older pin alone hold none,
// and one on another pin than the others fails the files gate, as do
// settings that pin the plugin elsewhere: init moves them all, the pin
// alone in the settings, missing ones written, or none, missing ones not
// written, and never back to an older Rumblestrip. Dependabot's file goes:
// Renovate replaces it, and both would propose every update twice.
func Write(dir string, fs []File) (r Report, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Report{}, fmt.Errorf("rumblestrip init: %w", err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	if r.HeldBy = callersHeld(root, fs); r.HeldBy == "" {
		r.HeldBy = settingsHeld(root, fs)
	}
	for _, f := range fs {
		if err := r.write(root, f); err != nil {
			return r, err
		}
	}
	for _, p := range []string{".github/dependabot.yml", ".github/dependabot.yaml"} {
		if err := r.remove(root, p); err != nil {
			return r, err
		}
	}
	return r, nil
}

func (r *Report) remove(root *os.Root, p string) error {
	err := root.Remove(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("rumblestrip init: %w", err)
	}
	r.Removed = append(r.Removed, p)
	return nil
}

func (r *Report) write(root *os.Root, f File) error {
	old, err := root.ReadFile(f.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return r.absent(root, f)
	}
	if err != nil {
		return fmt.Errorf("rumblestrip init: %w", err)
	}
	return r.present(root, f, old)
}

func (r *Report) absent(root *os.Root, f File) error {
	if r.HeldBy != "" && isPinned(f.Path) {
		r.Held = append(r.Held, f.Path)
		return nil
	}
	r.Written = append(r.Written, f.Path)
	return writeFile(root, f)
}

func (r *Report) present(root *os.Root, f File, old []byte) error {
	switch {
	case bytes.Equal(old, f.Content):
		r.Same = append(r.Same, f.Path)
	case r.HeldBy != "" && isPinned(f.Path):
		r.Held = append(r.Held, f.Path)
	case isCaller(f.Path):
		r.Repinned = append(r.Repinned, f.Path)
		return writeFile(root, f)
	case f.Path == SettingsFile:
		return r.repin(root, f, old)
	case f.Path == RenovateFile:
		return r.update(root, f, old)
	default:
		r.Kept = append(r.Kept, f.Path)
	}
	return nil
}

// WHY: the files that pin Rumblestrip move all together, or none.
func isPinned(p string) bool { return isCaller(p) || p == SettingsFile }

func writeFile(root *os.Root, f File) error {
	if err := root.MkdirAll(path.Dir(f.Path), 0o750); err != nil {
		return fmt.Errorf("rumblestrip init: %w", err)
	}
	if err := root.WriteFile(f.Path, f.Content, 0o600); err != nil {
		return fmt.Errorf("rumblestrip init: %w", err)
	}
	return nil
}

var (
	ownerLine      = regexp.MustCompile(`(?m)^      owner: (\S+)$`)
	updatesBotLine = regexp.MustCompile(`(?m)^      updates-bot: (\S+)$`)
	anyPin         = regexp.MustCompile(`@[0-9a-f]{40}(?: # \S+)?`)
	botLogin       = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*\[bot\]$`)
	branchName     = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
)

var errNoPin = errors.New("rumblestrip.yml pins no rumblestrip commit and release (rumblestrip-check.yml@<commit> # <tag>)")

// Pin returns the Rumblestrip version rumblestripYML, a repository's
// rumblestrip.yml, pins.
func Pin(rumblestripYML []byte) (Version, error) {
	v, ok := pin.First(rumblestripYML, "check")
	if !ok || v.Tag == "" {
		return Version{}, errNoPin
	}
	return v, nil
}

// Pinned returns the Rumblestrip commit rumblestripYML, a repository's
// rumblestrip.yml, pins.
func Pinned(rumblestripYML []byte) (string, error) {
	v, err := Pin(rumblestripYML)
	return v.Commit, err
}

// Required returns the name of the ruleset init applies to the default
// branch, and the checks it requires.
func Required() (name string, checks []string, err error) {
	data, err := files.ReadFile("files/ruleset.json")
	if err != nil {
		return "", nil, err
	}
	var r struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return "", nil, fmt.Errorf("rumblestrip init: its ruleset: %w", err)
	}
	checks, err = RequiredChecks(data)
	return r.Name, checks, err
}

// RequiredChecks returns the status checks a ruleset, as GitHub's API
// writes it, requires.
func RequiredChecks(ruleset []byte) ([]string, error) {
	var r struct {
		Rules []struct {
			Parameters struct {
				Checks []struct {
					Context string `json:"context"`
				} `json:"required_status_checks"`
			} `json:"parameters"`
		} `json:"rules"`
	}
	if err := json.Unmarshal(ruleset, &r); err != nil {
		return nil, fmt.Errorf("a ruleset: %w", err)
	}
	var out []string
	for _, rule := range r.Rules {
		for _, c := range rule.Parameters.Checks {
			out = append(out, c.Context)
		}
	}
	return out, nil
}

// WorkflowsFor returns the workflows rumblestrip init writes for the pin, the
// owner and the updates bot rumblestripYML, a repository's rumblestrip.yml,
// holds: what its rumblestrip.yml, rumblestrip-approval.yml and
// rumblestrip-renovate.yml must be.
//
// WHY: a Rumblestrip version may need other workflows, a trigger or a permission
// more; the repository's, pinned to that version, can't say so itself.
func WorkflowsFor(rumblestripYML []byte) ([]File, error) {
	v, err := Pin(rumblestripYML)
	if err != nil {
		return nil, err
	}
	owner := ownerLine.FindSubmatch(rumblestripYML)
	if owner == nil {
		return nil, errors.New("rumblestrip.yml names no owner (owner: <login>, under with:)")
	}
	bot, err := UpdatesBot(rumblestripYML)
	if err != nil {
		return nil, fmt.Errorf("%w: delete it and run rumblestrip init, which writes it", err)
	}
	return renderAll(Options{Version: v, Owner: string(owner[1]), UpdatesBot: bot}, workflowFiles())
}

// UpdatesBot returns the login of the bot rumblestripYML, a repository's
// rumblestrip.yml, names to the merge check as its updates App's.
func UpdatesBot(rumblestripYML []byte) (string, error) {
	bot := updatesBotLine.FindSubmatch(rumblestripYML)
	if bot == nil || !botLogin.Match(bot[1]) {
		return "", errors.New("rumblestrip.yml names no updates bot (updates-bot: <slug>[bot], under with:)")
	}
	return string(bot[1]), nil
}
