package initrepo

import (
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"slices"
)

// RenovateFile is the Renovate config init writes.
const RenovateFile = "renovate.json"

var errShape = errors.New("it isn't JSON as init writes it")

// RenovateWhy says why config, a repository's renovate.json, doesn't move
// the plugin's pin in the settings with the workflows' pins; "" when it
// does.
//
// WHY: Renovate moves the settings' pin only with init's manager of them.
// init writes renovate.json and keeps one the repository has, with the
// owner's own rules: the files gate says what it lacks.
func RenovateWhy(config []byte) string {
	have, err := managersIn(config)
	if err != nil {
		return errShape.Error() + ": delete it and run rumblestrip init, which writes it"
	}
	want, err := settingsManager()
	if err != nil {
		return err.Error()
	}
	if !slices.ContainsFunc(have, func(m any) bool { return reflect.DeepEqual(m, want) }) {
		return "it lacks the manager that moves the plugin's pin in " + SettingsFile + ": copy it from the renovate.json rumblestrip init writes, or delete it and run rumblestrip init"
	}
	return ""
}

// WHY: Renovate's keys are in its casing, which no struct tag here takes.
func managersIn(config []byte) ([]any, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(config, &top); err != nil {
		return nil, err
	}
	var ms []any
	if raw, ok := top["customManagers"]; ok {
		if err := json.Unmarshal(raw, &ms); err != nil {
			return nil, err
		}
	}
	return ms, nil
}

// WHY: init's own manager of the settings, from its renovate.json.
func settingsManager() (map[string]any, error) {
	config, err := files.ReadFile("files/" + RenovateFile)
	if err != nil {
		return nil, err
	}
	ms, err := managersIn(config)
	if err != nil || len(ms) != 1 {
		return nil, errShape
	}
	m, ok := ms[0].(map[string]any)
	if !ok {
		return nil, errShape
	}
	return m, nil
}

// WHY: the pin counts only as Renovate reads it, with init's manager of
// the settings, once and once only.
func renovatePin(settings []byte) (Version, error) {
	re, err := managerPattern()
	if err != nil {
		return Version{}, err
	}
	found := re.FindAllSubmatch(settings, -1)
	digest, value := re.SubexpIndex("currentDigest"), re.SubexpIndex("currentValue")
	if len(found) != 1 || digest < 0 || value < 0 {
		return Version{}, errShape
	}
	return Version{Tag: string(found[0][value]), Commit: string(found[0][digest])}, nil
}

func managerPattern() (*regexp.Regexp, error) {
	m, err := settingsManager()
	if err != nil {
		return nil, err
	}
	match, ok := m["matchStrings"].([]any)
	if !ok || len(match) != 1 {
		return nil, errShape
	}
	pattern, ok := match[0].(string)
	if !ok {
		return nil, errShape
	}
	return regexp.Compile(pattern)
}
