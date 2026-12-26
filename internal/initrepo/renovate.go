package initrepo

import (
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"slices"
)

// RenovateFile is the Renovate config init writes.
const RenovateFile = "renovate.json"

var errNoGroup = errors.New("it groups no pins of the workflows, which the settings' must move with")

// RenovateWhy says why config, a repository's renovate.json, doesn't move
// the plugin's pin in the settings with the workflows' pins; "" when it
// does.
func RenovateWhy(config []byte) string {
	edits, err := renovateEdits(config)
	switch {
	case err != nil:
		return err.Error() + ": delete it and run rumblestrip init, which writes it"
	case len(edits) > 0:
		return "it doesn't move the plugin's pin in " + SettingsFile + " with the workflows' pins: run rumblestrip init, which adds what moves it"
	}
	return ""
}

// WHY: renovate.json holds the owner's own rules too: init adds the
// manager that moves the settings' pin, and groups it with the workflows'
// pins, and keeps the rest. A config it can't read it keeps as it is:
// the files gate says so.
func (r *Report) update(root *os.Root, f File, old []byte) error {
	moved, ok := withSettingsManager(old)
	if !ok {
		r.Kept = append(r.Kept, f.Path)
		return nil
	}
	r.Updated = append(r.Updated, f.Path)
	return writeFile(root, File{f.Path, moved})
}

// WHY: a config that needs no edit, or still lacks what moves the pin
// once edited, init keeps as it is.
func withSettingsManager(config []byte) ([]byte, bool) {
	edits, err := renovateEdits(config)
	if err != nil || len(edits) == 0 {
		return nil, false
	}
	moved := applied(config, edits)
	return moved, RenovateWhy(moved) == ""
}

// WHY: Renovate moves the settings' pin only with the manager there, as
// init writes it, enabled, and grouped with the workflows' pins.
func renovateEdits(config []byte) ([]edit, error) {
	if !json.Valid(config) {
		return nil, errShape
	}
	top, err := members(config, whole(config))
	if err != nil {
		return nil, err
	}
	want, err := settingsManager()
	if err != nil {
		return nil, err
	}
	d := doc{config, top}
	enabled, err := d.enabledEdits()
	if err != nil {
		return nil, err
	}
	grouped, err := d.groupEdits()
	if err != nil {
		return nil, err
	}
	manager, err := d.managerEdits(want)
	return slices.Concat(enabled, grouped, manager), err
}

const regexManager = `"custom.regex"`

// WHY: an enabledManagers list runs only the managers it names.
func (d doc) enabledEdits() ([]edit, error) {
	s, ok := find(d.top, "enabledManagers")
	if !ok {
		return nil, nil
	}
	l, err := d.strings(s)
	if err != nil || l.has(regexManager) {
		return nil, err
	}
	return []edit{appendTo(d.text, l.list, func(string) string { return regexManager })}, nil
}

// WHY: Renovate moves the pins one group names in one pull request: the
// settings' with the workflows', or the files gate fails on each.
func (d doc) groupEdits() ([]edit, error) {
	s, ok := find(d.top, "packageRules")
	rules, err := items(d.text, s)
	if !ok || err != nil {
		return nil, errNoGroup
	}
	var out []edit
	groups := 0
	for _, rule := range rules {
		e, grouping, err := d.groupEdit(rule)
		if err != nil {
			return nil, err
		}
		if grouping {
			groups++
		}
		out = append(out, e...)
	}
	if groups == 0 {
		return nil, errNoGroup
	}
	return out, nil
}

// WHY: a rule that groups the workflows' pins takes the settings' too.
func (d doc) groupEdit(rule span) ([]edit, bool, error) {
	ms, err := members(d.text, rule)
	if err != nil {
		return nil, false, err
	}
	s, ok := find(ms, "matchManagers")
	_, named := find(ms, "groupName")
	if !ok || !named {
		return nil, false, nil
	}
	l, err := d.strings(s)
	if err != nil || !l.has(`"github-actions"`) {
		return nil, false, err
	}
	if l.has(regexManager) {
		return nil, true, nil
	}
	return []edit{appendTo(d.text, l.list, func(string) string { return regexManager })}, true, nil
}

// WHY: the manager that reads the settings is init's: an older one, read
// by the file it reads, init replaces.
func (d doc) managerEdits(want manager) ([]edit, error) {
	s, ok := find(d.top, "customManagers")
	if !ok {
		return []edit{appendTo(d.text, d.list(), memberText("customManagers", want.doc, want.array))}, nil
	}
	ms, err := items(d.text, s)
	if err != nil {
		return nil, err
	}
	for _, m := range ms {
		raw := d.text[m.start:m.end]
		switch {
		case sameJSON(raw, want.raw()):
			return nil, nil
		case readsFile(raw, want.file):
			return []edit{{m, reindented(want.raw(), lineIndent(want.doc, want.item.start), lineIndent(d.text, m.start))}}, nil
		}
	}
	add := func(indent string) string {
		return reindented(want.raw(), lineIndent(want.doc, want.item.start), indent)
	}
	return []edit{appendTo(d.text, list{s, ms}, add)}, nil
}

// WHY: init copies its own manager of the settings, from its
// renovate.json, and knows an older one by the file it reads.
type manager struct {
	doc         []byte
	array, item span
	file        string
}

func (m manager) raw() []byte { return m.doc[m.item.start:m.item.end] }

func settingsManager() (manager, error) {
	config, err := files.ReadFile("files/" + RenovateFile)
	if err != nil {
		return manager{}, err
	}
	top, err := members(config, whole(config))
	s, ok := find(top, "customManagers")
	if err != nil || !ok {
		return manager{}, errShape
	}
	ms, err := items(config, s)
	if err != nil || len(ms) != 1 {
		return manager{}, errShape
	}
	patterns := filePatterns(config[ms[0].start:ms[0].end])
	if len(patterns) != 1 {
		return manager{}, errShape
	}
	return manager{config, s, ms[0], patterns[0]}, nil
}

func readsFile(raw []byte, file string) bool {
	return slices.Contains(filePatterns(raw), file)
}

// WHY: the files a manager reads, by the patterns Renovate's config, in
// its casing, names them.
func filePatterns(raw []byte) []string {
	var m map[string]json.RawMessage
	var patterns []string
	if json.Unmarshal(raw, &m) != nil || json.Unmarshal(m["managerFilePatterns"], &patterns) != nil {
		return nil
	}
	return patterns
}

// WHY: a list of managers is read, and added to, as quoted strings.
type stringList struct {
	list
	values []string
}

func (d doc) strings(s span) (stringList, error) {
	its, err := items(d.text, s)
	if err != nil {
		return stringList{}, err
	}
	l := stringList{list: list{s, its}}
	for _, it := range its {
		l.values = append(l.values, string(d.text[it.start:it.end]))
	}
	return l, nil
}

// WHY: quoted, as JSON writes the string.
func (l stringList) has(quoted string) bool { return slices.Contains(l.values, quoted) }

// WHY: the pin counts only as Renovate reads it, with init's manager of
// the settings, once and once only.
func renovatePin(settings []byte) (Version, error) {
	m, err := settingsManager()
	if err != nil {
		return Version{}, err
	}
	var fields map[string]json.RawMessage
	var match []string
	if err := json.Unmarshal(m.raw(), &fields); err != nil || json.Unmarshal(fields["matchStrings"], &match) != nil || len(match) != 1 {
		return Version{}, errShape
	}
	re, err := regexp.Compile(match[0])
	if err != nil {
		return Version{}, err
	}
	found := re.FindAllSubmatch(settings, -1)
	if len(found) != 1 {
		return Version{}, errShape
	}
	digest, value := re.SubexpIndex("currentDigest"), re.SubexpIndex("currentValue")
	if digest < 0 || value < 0 {
		return Version{}, errShape
	}
	return Version{Tag: string(found[0][value]), Commit: string(found[0][digest])}, nil
}
