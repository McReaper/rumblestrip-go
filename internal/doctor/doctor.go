// Package doctor says what stands between a repository and Rumblestrip
// working on it, changing nothing: each piece init sets, and the image
// the repository's pin runs.
package doctor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/initrepo"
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
	return []Line{app(r), secrets(ctx, r), ruleset(ctx, r), pushProtection(ctx, r), image(ctx, r)}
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

func secrets(ctx context.Context, r Repository) Line {
	var got struct {
		Secrets []struct {
			Name string `json:"name"`
		} `json:"secrets"`
	}
	if err := r.get(ctx, "repos/"+r.Name+"/actions/secrets", &got); err != nil {
		return Line{false, "the App's secrets: " + err.Error()}
	}
	var names []string
	for _, s := range got.Secrets {
		names = append(names, s.Name)
	}
	missing, _ := diff([]string{"RUMBLESTRIP_APP_CLIENT_ID", "RUMBLESTRIP_APP_KEY"}, names)
	if len(missing) > 0 {
		return Line{false, "the App's secrets: " + strings.Join(missing, " and ") + " missing, so Rumblestrip can't merge: run rumblestrip init github --repo " + r.Name}
	}
	return Line{true, "the App's secrets: both there, so Rumblestrip merges as the App"}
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
	published, err := r.Published(ctx, "sha-"+commit)
	switch {
	case err != nil:
		return Line{false, "the pin: is Rumblestrip's image for " + commit[:7] + " published? " + err.Error()}
	case !published:
		return Line{false, "the pin: rumblestrip.yml pins " + commit[:7] + ", whose image Rumblestrip never published, so every gate fails to start: pin a release"}
	}
	return Line{true, "the pin: rumblestrip.yml pins " + commit[:7] + ", and its image is published"}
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
