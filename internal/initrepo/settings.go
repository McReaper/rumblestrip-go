package initrepo

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"

	"github.com/McReaper/rumblestrip-go/internal/pin"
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
// agent's commits, as in Rumblestrip's merge commits. A release is a
// version alone, so nothing else in the settings passes for one.
var (
	builtWith  = regexp.MustCompile(`Built-with: Rumblestrip (?:(v\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?) )?<`)
	trailer    = regexp.MustCompile(`Built-with: Rumblestrip [^"\\]*`)
	fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

var (
	errNotSettings   = errors.New("it isn't Claude Code's settings, as JSON")
	errNoMarketplace = errors.New(`it names no marketplace "rumblestrip-go" from McReaper/rumblestrip-go on GitHub, which the plugin comes from`)
)

// PluginPin returns the Rumblestrip version settings, a repository's
// .claude/settings.json, pins the plugin at: the commit its marketplace
// is at, and the release the agent's commits name.
func PluginPin(settings []byte) (Version, error) {
	s, err := readSettings(settings)
	if err != nil {
		return Version{}, fmt.Errorf("%w (%w)", errNotSettings, err)
	}
	m, ok := s.marketplaces["rumblestrip-go"]
	if !ok || m.Source.Source != "github" || m.Source.Repo != pin.Repository {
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
	case errors.Is(err, errNotSettings):
		return err.Error() + ": delete it and run rumblestrip init, which writes it"
	case err != nil:
		return err.Error() + ": run rumblestrip init, which pins it as the workflows"
	case got != v:
		return fmt.Sprintf("it pins the plugin at %s (%.7s), and the workflows Rumblestrip at %s (%.7s): run rumblestrip init, which moves it to theirs", got.Tag, got.Commit, v.Tag, v.Commit)
	}
	return renovateReads(settings, v)
}

// WHY: Renovate and the merge check read the pin in the text, with
// init's manager of the settings: settings that pin the plugin for Claude
// Code otherwise, nothing moves.
func renovateReads(settings []byte, v Version) string {
	if got, err := renovatePin(settings); err != nil || got != v {
		return "Renovate can't read the pin as init lays it out: delete it and run rumblestrip init, which writes it"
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

// WHY: the settings may hold the owner's own lines too, a deny rule more:
// init moves settings that differ from its own by the pin alone, and keeps
// any other, which the files gate then names.
func (r *Report) repin(root *os.Root, f File, old []byte) error {
	if !bytes.Equal(withPin(old, pinOf(f.Content)), f.Content) {
		r.Kept = append(r.Kept, f.Path)
		return nil
	}
	r.Repinned = append(r.Repinned, f.Path)
	return writeFile(root, f)
}

func pinOf(settings []byte) Version {
	v, err := PluginPin(settings)
	if err != nil {
		return Version{}
	}
	return v
}

var refField = regexp.MustCompile(`"ref": "[0-9a-f]{40}"`)

// WHY: the pin stands in the marketplace's ref and in the trailer of the
// agent's commits.
func withPin(settings []byte, v Version) []byte {
	out := refField.ReplaceAll(settings, []byte(`"ref": "`+v.Commit+`"`))
	return trailer.ReplaceAll(out, []byte("Built-with: Rumblestrip "+v.Tag+" <https://github.com/McReaper/rumblestrip-go>"))
}
