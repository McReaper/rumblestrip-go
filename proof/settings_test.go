package proof_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapp"
	"github.com/McReaper/rumblestrip-go/internal/staledocs"
)

type claudeSettings struct {
	Marketplaces   map[string]any  `json:"extraKnownMarketplaces"`
	EnabledPlugins map[string]bool `json:"enabledPlugins"`
	Permissions    struct {
		Deny []string `json:"deny"`
	} `json:"permissions"`
	Hooks map[string][]struct {
		Matcher string `json:"matcher"`
		Hooks   []struct {
			Command string `json:"command"`
		} `json:"hooks"`
	} `json:"hooks"`
}

// WHY: deny rules a plugin can't carry; the repository's settings, written
// by rumblestrip init, hold them and turn Rumblestrip's plugin on, managed settings do
// both where the agent can't undo them, and the plugin's hooks refuse what
// a deny rule's text misses (git -C . push). Managed settings name no
// marketplace: theirs would replace the repository's, which pins the
// plugin where the workflows pin Rumblestrip. The session's end hook runs
// when Claude Code exits, not on /clear or /resume, which go on in the same
// process.
func TestTheAgentSettingsDenyBypassesAndThePluginRunsRumblestripsHooks(t *testing.T) {
	parallel(t)
	var project, managed, plugin claudeSettings
	decodeJSON(t, initFiles(t)[".claude/settings.json"], &project)
	readJSON(t, "../docs/managed-settings.json", &managed)
	if managed.Marketplaces != nil {
		t.Errorf("the managed settings name a marketplace, which replaces the repository's pinned one: %v", managed.Marketplaces)
	}
	readJSON(t, "../plugin/hooks/hooks.json", &plugin)
	for _, want := range []string{"Bash(git commit --no-verify *)", "Bash(git push --force *)", "Bash(git push --force-with-lease * main)", "Bash(gh pr merge *)", "Edit(./.github/**)"} {
		if !slices.Contains(project.Permissions.Deny, want) {
			t.Errorf("deny lacks %s", want)
		}
	}
	// WHY: the agent rebases its own pull request while the owner hasn't
	// approved it; main's ruleset refuses any force push there anyway.
	if slices.Contains(project.Permissions.Deny, "Bash(git push --force-with-lease *)") {
		t.Error("deny refuses --force-with-lease on the agent's own branches")
	}
	if !slices.Equal(project.Permissions.Deny, managed.Permissions.Deny) || !project.EnabledPlugins["rumblestrip@rumblestrip-go"] || !managed.EnabledPlugins["rumblestrip@rumblestrip-go"] {
		t.Errorf("the repository's and the managed settings differ: %+v, %+v", project, managed)
	}
	for event, command := range map[string]string{"PreToolUse": "hook pre-tool", "PostToolUse": "hook post-edit", "SessionEnd": "hook session-end"} {
		groups := plugin.Hooks[event]
		if len(groups) == 0 || len(groups[0].Hooks) == 0 || !strings.Contains(groups[0].Hooks[0].Command, `"${CLAUDE_PLUGIN_ROOT}/bin/rumblestrip" `+command) {
			t.Errorf("the plugin's %s hook does not run rumblestrip %s: %+v", event, command, groups)
		}
	}
	if stop, ok := plugin.Hooks["Stop"]; ok {
		t.Errorf("the plugin has a Stop hook, which runs at each of the agent's replies; the work is checked before a push: %+v", stop)
	}
	if end := plugin.Hooks["SessionEnd"]; len(end) > 0 {
		matcher := regexp.MustCompile("^(" + end[0].Matcher + ")$")
		for reason, runs := range map[string]bool{"prompt_input_exit": true, "logout": true, "other": true, "clear": false, "resume": false} {
			if matcher.MatchString(reason) != runs {
				t.Errorf("the session's end hook, matching %q, runs on %s: %t", end[0].Matcher, reason, !runs)
			}
		}
	}
}

// WHY: the owner asks the agent to turn a gate off or back on, so the
// settings let it edit the gates file, and deny the other files Rumblestrip
// keeps in .rumblestrip/. The pre-tool hook refuses any other file there.
func TestTheAgentSettingsLetTheAgentEditTheGatesAndNoOtherRumblestripFile(t *testing.T) {
	parallel(t)
	var project claudeSettings
	decodeJSON(t, initFiles(t)[".claude/settings.json"], &project)
	var denied []string
	for _, rule := range project.Permissions.Deny {
		if f, ok := strings.CutPrefix(rule, "Edit(./.rumblestrip/"); ok {
			denied = append(denied, ".rumblestrip/"+strings.TrimSuffix(f, ")"))
		}
	}
	if want := []string{ghapp.RepoFile, staledocs.File}; !slices.Equal(denied, want) {
		t.Errorf("the settings deny editing %q in .rumblestrip/, want %q and never %s", denied, want, guard.GatesFile)
	}
}

// WHY: the commit on the default branch is Rumblestrip's merge job's; the
// agent's own commits and pull requests name Rumblestrip, not Claude, without
// a prompt saying so, and the commits the release, as the merge job's do.
func TestTheSettingsNameRumblestripInTheAgentsCommitsAndPullRequests(t *testing.T) {
	parallel(t)
	var settings struct {
		Attribution struct {
			Commit     string `json:"commit"`
			PR         string `json:"pr"`
			SessionURL *bool  `json:"sessionUrl"`
		} `json:"attribution"`
	}
	decodeJSON(t, initFiles(t)[".claude/settings.json"], &settings)
	a := settings.Attribution
	if a.Commit != "Co-authored-by: OWNER <1+OWNER@users.noreply.github.com>\nBuilt-with: Rumblestrip v0.2.0 <https://github.com/McReaper/rumblestrip-go>" ||
		!strings.HasSuffix(a.PR, "Built with [Rumblestrip](https://github.com/McReaper/rumblestrip-go)") ||
		a.SessionURL == nil || *a.SessionURL {
		t.Errorf("attribution = %+v", a)
	}
}
