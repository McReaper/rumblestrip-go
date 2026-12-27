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

// WHY: Renovate and the merge check read the pin in the text, as init lays
// out the marketplace entry, and before the commit attribution: settings
// that pin the plugin for Claude Code otherwise, nothing moves.
func renovateReads(settings []byte, v Version) string {
	written, err := render("settings.json", templateData{Version: v, Owner: "owner", OwnerEmail: "owner@example.com"})
	if err != nil {
		return err.Error()
	}
	have, ok := marketplaceEntry(settings)
	ours, oursOK := marketplaceEntry(written)
	if !ok || !oursOK || string(settings[have.start:have.end]) != reindented(written[ours.start:ours.end], lineIndent(written, ours.start), lineIndent(settings, have.start)) {
		return "its marketplace entry isn't laid out as init writes it, so Renovate can't move the pin: run rumblestrip init, which writes it again"
	}
	if got, err := renovatePin(settings); err != nil || got != v {
		return "Renovate can't read the pin, which it reads only with the marketplaces before the attribution: put extraKnownMarketplaces before attribution"
	}
	return ""
}

func marketplaceEntry(settings []byte) (span, bool) {
	top, err := members(settings, whole(settings))
	s, ok := find(top, "extraKnownMarketplaces")
	if err != nil || !ok {
		return span{}, false
	}
	ms, err := members(settings, s)
	if err != nil {
		return span{}, false
	}
	return find(ms, "rumblestrip-go")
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
// plugin: init puts Rumblestrip's pin in them alone, its marketplace
// entry whole and the release in the trailer, and keeps the rest. Settings
// it can't read it keeps as they are: the files gate says so.
func (r *Report) repin(root *os.Root, f File, old []byte) error {
	edits, ok := settingsEdits(old, f.Content)
	moved := applied(old, edits)
	if !ok || len(edits) == 0 || PluginWhy(moved, pinOf(f.Content)) != "" {
		r.Kept = append(r.Kept, f.Path)
		return nil
	}
	r.Repinned = append(r.Repinned, f.Path)
	return writeFile(root, File{f.Path, moved})
}

func pinOf(settings []byte) Version {
	v, err := PluginPin(settings)
	if err != nil {
		return Version{}
	}
	return v
}

// WHY: settings that aren't a JSON object init can't edit.
func settingsEdits(old, next []byte) ([]edit, bool) {
	if !json.Valid(old) {
		return nil, false
	}
	o, err := members(old, whole(old))
	n, nerr := members(next, whole(next))
	if err != nil || nerr != nil {
		return nil, false
	}
	var out []edit
	for _, e := range []entry{{"extraKnownMarketplaces", "rumblestrip-go", replaced}, {"attribution", "commit", withTrailer}} {
		edits, err := e.put(doc{old, o}, doc{next, n})
		if err != nil {
			return nil, false
		}
		out = append(out, edits...)
	}
	return out, true
}

// WHY: an object's members, read once, and its text, to edit.
type doc struct {
	text []byte
	top  []member
}

func (d doc) list() list {
	return list{span{bytes.IndexByte(d.text, '{'), len(d.text)}, spans(d.top)}
}

// WHY: init's entries are members of objects the settings may lack.
func (d doc) nested(key string) (list, []member, bool, error) {
	s, ok := find(d.top, key)
	if !ok {
		return list{}, nil, false, nil
	}
	ms, err := members(d.text, s)
	return list{s, spans(ms)}, ms, ok, err
}

// WHY: each member init writes in the settings takes init's in its own
// way: the marketplace entry whole, the commit attribution its trailer.
type entry struct {
	outer, key string
	change     func(cur []byte, want string) string
}

// WHY: the member next has, put in old: in place of old's own, added to
// old's object, or with next's object whole where old has none.
func (e entry) put(old, next doc) ([]edit, error) {
	_, nms, _, err := next.nested(e.outer)
	want, ok := find(nms, e.key)
	if err != nil || !ok {
		return nil, errShape
	}
	l, oms, ok, err := old.nested(e.outer)
	switch {
	case err != nil:
		return nil, err
	case !ok:
		outer, _ := find(next.top, e.outer)
		return []edit{appendTo(old.text, old.list(), memberText(e.outer, next.text, outer))}, nil
	}
	cur, ok := find(oms, e.key)
	if !ok {
		return []edit{appendTo(old.text, l, memberText(e.key, next.text, want))}, nil
	}
	have := old.text[cur.start:cur.end]
	text := e.change(have, reindented(next.text[want.start:want.end], lineIndent(next.text, want.start), lineIndent(old.text, cur.start)))
	if text == string(have) {
		return nil, nil
	}
	return []edit{{cur, text}}, nil
}

// WHY: a member init adds carries its value as init's file lays it out.
func memberText(key string, from []byte, s span) func(indent string) string {
	return func(indent string) string {
		k, err := json.Marshal(key)
		if err != nil {
			return ""
		}
		return string(k) + ": " + reindented(from[s.start:s.end], lineIndent(from, s.start), indent)
	}
}

// WHY: Rumblestrip's marketplace entry is init's whole, as init lays it
// out, which Renovate and the merge check read.
func replaced(_ []byte, want string) string { return want }

// WHY: the commit attribution is the owner's but for its trailer, which
// names the release: init moves it, or adds it where it's gone.
func withTrailer(cur []byte, want string) string {
	add := trailer.FindString(want)
	switch {
	case add == "" || len(cur) < 2 || cur[0] != '"':
		return string(cur)
	case builtWith.Match(cur):
		return string(builtWith.ReplaceAllLiteral(cur, builtWith.Find([]byte(want))))
	case len(cur) == 2:
		return `"` + add + `"`
	}
	return string(cur[:len(cur)-1]) + `\n` + add + `"`
}
