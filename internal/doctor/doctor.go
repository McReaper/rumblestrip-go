// Package doctor says what stands between a repository and Rumblestrip
// working on it, changing nothing: each piece init sets, the image the
// repository's pin runs, and the plugin at that pin.
package doctor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/initrepo"
	"github.com/McReaper/rumblestrip-go/internal/pin"
	"github.com/McReaper/rumblestrip-go/internal/platform/files"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapp"
)

// Line is one piece doctor checks: whether it holds, and what it found or
// what to run.
type Line struct {
	OK   bool
	Text string
}

// Repository is what doctor reads.
type Repository struct {
	Name      string    // owner/name on GitHub
	Dir       string    // its clone
	API       ghapi.API // as the owner
	Published func(ctx context.Context, tag string) (bool, error)
}

// Run checks each piece Rumblestrip needs on r, in the order init sets them.
func Run(ctx context.Context, r Repository) []Line {
	have := secretNames(ctx, r)
	return []Line{
		app(r), updates(ctx, r),
		have.check(appSecrets{"the App's secrets", "RUMBLESTRIP_APP", "Rumblestrip can't merge", "Rumblestrip merges as the App"}),
		have.check(appSecrets{"the updates App's secrets", "RENOVATE_APP", "Renovate can't run", "Renovate runs as the updates App"}),
		ruleset(ctx, r), pushProtection(ctx, r), image(ctx, r), plugin(r),
	}
}

func app(r Repository) Line {
	id, err := ghapp.RepoApp(r.Dir)
	switch {
	case errors.Is(err, ghapp.ErrNoRepoApp):
		return Line{false, "the agent's App: " + ghapp.RepoFile + " names none, so the agent can't act as one: run rumblestrip init"}
	case err != nil:
		return Line{false, "the agent's App: " + err.Error()}
	}
	return Line{true, "the agent's App: " + ghapp.RepoFile + " names " + id}
}

type secretList struct {
	repo  string
	names []string
	err   error
}

func secretNames(ctx context.Context, r Repository) secretList {
	var got struct {
		Secrets []struct {
			Name string `json:"name"`
		} `json:"secrets"`
	}
	if err := r.get(ctx, "repos/"+r.Name+"/actions/secrets", &got); err != nil {
		return secretList{repo: r.Name, err: err}
	}
	l := secretList{repo: r.Name}
	for _, s := range got.Secrets {
		l.names = append(l.names, s.Name)
	}
	return l
}

// WHY: each App's workflow mints its token from the App's Client ID and
// key, which init github stores as two secrets named alike.
type appSecrets struct {
	line, prefix, without, with string
}

func (l secretList) check(s appSecrets) Line {
	if l.err != nil {
		return Line{false, s.line + ": " + l.err.Error()}
	}
	missing, _ := diff([]string{s.prefix + "_CLIENT_ID", s.prefix + "_KEY"}, l.names)
	if len(missing) > 0 {
		return Line{false, s.line + ": " + strings.Join(missing, " and ") + " missing, so " + s.without + ": run rumblestrip init github --repo " + l.repo}
	}
	return Line{true, s.line + ": both there, so " + s.with}
}

func pushProtection(ctx context.Context, r Repository) Line {
	var got struct {
		Security struct {
			PushProtection struct {
				Status string `json:"status"`
			} `json:"secret_scanning_push_protection"`
		} `json:"security_and_analysis"`
	}
	if err := r.get(ctx, "repos/"+r.Name, &got); err != nil {
		return Line{false, "push protection: " + err.Error()}
	}
	if got.Security.PushProtection.Status != "enabled" {
		return Line{false, "push protection: GitHub doesn't refuse a push that holds a secret: run rumblestrip init github --repo " + r.Name + ", which a private repository needs GitHub Secret Protection for"}
	}
	return Line{true, "push protection: GitHub refuses a push that holds a known secret"}
}

func image(ctx context.Context, r Repository) Line {
	data, err := files.ReadIn(r.Dir, ".github/workflows/rumblestrip.yml")
	if err != nil {
		return Line{false, "the pin: no .github/workflows/rumblestrip.yml: run rumblestrip init"}
	}
	commit, err := initrepo.Pinned(data)
	if err != nil {
		return Line{false, "the pin: " + err.Error()}
	}
	published, err := r.Published(ctx, pin.ImageTag(commit))
	switch {
	case err != nil:
		return Line{false, "the pin: is Rumblestrip's image for " + commit[:7] + " published? " + err.Error()}
	case !published:
		return Line{false, "the pin: rumblestrip.yml pins " + commit[:7] + ", whose image Rumblestrip never published, so every gate fails to start: pin a release"}
	}
	return Line{true, "the pin: rumblestrip.yml pins " + commit[:7] + ", and its image is published"}
}

// WHY: the plugin's hooks, rules and skills are Rumblestrip's at the
// commit the settings name: another than the workflows' tells the agent of
// checks its version lacks, or misses some it has. Renovate must move it
// with them, or the next release leaves it behind.
func plugin(r Repository) Line {
	settings, err := files.ReadIn(r.Dir, initrepo.SettingsFile)
	if err != nil {
		return Line{false, "the plugin: no " + initrepo.SettingsFile + ", so Claude Code doesn't turn Rumblestrip's plugin on: run rumblestrip init"}
	}
	data, err := files.ReadIn(r.Dir, ".github/workflows/rumblestrip.yml")
	v, pinErr := initrepo.Pin(data)
	if err != nil || pinErr != nil {
		// WHY: without rumblestrip.yml, or a pin in it, the pin's line says so.
		return Line{true, "the plugin: " + initrepo.SettingsFile + " turns it on"}
	}
	if why := initrepo.PluginWhy(settings, v); why != "" {
		return Line{false, "the plugin: " + initrepo.SettingsFile + ": " + why}
	}
	// WHY: without renovate.json, the updates' line says so.
	if config, err := files.ReadIn(r.Dir, initrepo.RenovateFile); err == nil {
		if why := initrepo.RenovateWhy(config); why != "" {
			return Line{false, "the plugin: " + initrepo.RenovateFile + ": " + why}
		}
	}
	return Line{true, "the plugin: " + initrepo.SettingsFile + " turns it on at " + v.Tag + ", the workflows' pin, and Renovate moves it with them"}
}

func (r Repository) get(ctx context.Context, path string, out any) error {
	body, err := r.API.Call(ctx, ghapi.Request{Method: "GET", Path: path})
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("GitHub's answer to %s: %w", path, err)
	}
	return nil
}
