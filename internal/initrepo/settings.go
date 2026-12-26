package initrepo

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"

	"golang.org/x/mod/semver"
)

// SettingsFile is the Claude Code settings init writes: they turn
// Rumblestrip's plugin on, at the version the workflows pin, and hold the
// deny rules.
const SettingsFile = ".claude/settings.json"

// WHY: the plugin's hooks, rules and skills come from the marketplace the
// settings name, at the commit its ref names: Rumblestrip's pin, as the
// workflows have it. JSON holds no comment, so the release that commit
// is, which Renovate moves the pin by, is in the Built-with trailer of the
// agent's commits, as in Rumblestrip's merge commits.
var (
	pluginRef  = regexp.MustCompile(`"repo": "McReaper/rumblestrip-go"(?:,\s*"ref": "[^"]*")?`)
	builtWith  = regexp.MustCompile(`Built-with: Rumblestrip (?:(v\S+) )?<`)
	fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

var errNoMarketplace = errors.New(`it names no marketplace "rumblestrip-go" from McReaper/rumblestrip-go on GitHub, which the plugin comes from`)

// PluginPin returns the Rumblestrip version settings, a repository's
// .claude/settings.json, pins the plugin at: the commit its marketplace
// is at, and the release the agent's commits name.
func PluginPin(settings []byte) (Version, error) {
	s, err := readSettings(settings)
	if err != nil {
		return Version{}, fmt.Errorf("%w, as it isn't Claude Code's settings (%w)", errNoMarketplace, err)
	}
	m, ok := s.marketplaces["rumblestrip-go"]
	if !ok || m.Source.Source != "github" || m.Source.Repo != "McReaper/rumblestrip-go" {
		return Version{}, errNoMarketplace
	}
	release := builtWith.FindStringSubmatch(s.attribution.Commit)
	if !fullCommit.MatchString(m.Source.Ref) || release == nil || release[1] == "" {
		return Version{}, errors.New("it names no commit for the plugin's marketplace (its ref), or no release in the agent's commits (Built-with: Rumblestrip <tag> <url>)")
	}
	return Version{Tag: release[1], Commit: m.Source.Ref}, nil
}

type claudeSettings struct {
	marketplaces map[string]struct {
		Source struct {
			Source string `json:"source"`
			Repo   string `json:"repo"`
			Ref    string `json:"ref"`
		} `json:"source"`
	}
	attribution struct {
		Commit string `json:"commit"`
	}
}

// WHY: the settings' keys are Claude Code's, in its casing.
func readSettings(settings []byte) (s claudeSettings, err error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(settings, &top); err != nil {
		return s, err
	}
	err = errors.Join(field(top, "extraKnownMarketplaces", &s.marketplaces), field(top, "attribution", &s.attribution))
	return s, err
}

// WHY: a key the settings lack decodes as nothing.
func field(top map[string]json.RawMessage, key string, v any) error {
	raw, ok := top[key]
	if !ok {
		return nil
	}
	return json.Unmarshal(raw, v)
}

// PluginWhy says why settings, a repository's .claude/settings.json, don't
// pin the plugin at v, the version its workflows pin; "" when they do.
func PluginWhy(settings []byte, v Version) string {
	got, err := PluginPin(settings)
	switch {
	case errors.Is(err, errNoMarketplace):
		return err.Error() + ": delete it and run rumblestrip init, which writes it"
	case err != nil:
		return err.Error() + ": run rumblestrip init, which pins it as the workflows"
	case got != v:
		return fmt.Sprintf("it pins the plugin at %s (%.7s), and the workflows Rumblestrip at %s (%.7s): run rumblestrip init, which moves it to theirs", got.Tag, got.Commit, v.Tag, v.Commit)
	}
	return ""
}

// WHY: init moves the pin forward only, so settings pinned at a later
// release than its own hold the callers as they are, and themselves.
func settingsHeld(root *os.Root, fs []File) string {
	i := slices.IndexFunc(fs, func(f File) bool { return f.Path == SettingsFile })
	if i < 0 {
		return ""
	}
	old, err := root.ReadFile(SettingsFile)
	if err != nil {
		return ""
	}
	was, is := settingsRelease(old), settingsRelease(fs[i].Content)
	if semver.IsValid(was) && semver.Compare(was, is) > 0 {
		return SettingsFile + " pins " + was + ", newer than this init's " + is + ": run the rumblestrip of that release or a later one"
	}
	return ""
}

func settingsRelease(content []byte) string {
	m := builtWith.FindSubmatch(content)
	if m == nil {
		return ""
	}
	return string(m[1])
}

// WHY: the settings hold the owner's own too, a deny rule more, another
// plugin: init moves Rumblestrip's pin in them alone, to the one it
// writes, and adds it where an older init wrote none. Settings that name
// no Rumblestrip marketplace it keeps as they are: the files gate says so.
func (r *Report) repin(root *os.Root, f File, old []byte) error {
	moved := old
	if ref, release := pluginRef.Find(f.Content), builtWith.Find(f.Content); ref != nil && release != nil && pluginRef.Match(old) {
		moved = builtWith.ReplaceAllLiteral(pluginRef.ReplaceAllLiteral(old, ref), release)
	}
	if bytes.Equal(moved, old) {
		r.Kept = append(r.Kept, f.Path)
		return nil
	}
	r.Repinned = append(r.Repinned, f.Path)
	return writeFile(root, File{f.Path, moved})
}
