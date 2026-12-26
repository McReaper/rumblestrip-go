package doctor

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/initrepo"
	"github.com/McReaper/rumblestrip-go/internal/platform/files"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapp"
)

// WHY: Renovate runs every night from the caller init writes, and reads
// renovate.json, which it needs: without either, no update comes. A
// Dependabot left beside it proposes every update twice. The merge check
// runs three gates on the updates bot's signed commits, so that bot must
// be an App's, and never the agent's.
func updates(ctx context.Context, r Repository) Line {
	for _, f := range []string{".github/workflows/rumblestrip-renovate.yml", "renovate.json"} {
		if _, err := files.ReadIn(r.Dir, f); err != nil {
			return Line{false, "the updates: no " + f + ", so Renovate proposes none: run rumblestrip init"}
		}
	}
	for _, f := range []string{".github/dependabot.yml", ".github/dependabot.yaml"} {
		if _, err := files.ReadIn(r.Dir, f); err == nil {
			return Line{false, "the updates: " + f + " is still there, so Dependabot proposes every update Renovate does: run rumblestrip init, which removes it"}
		}
	}
	// WHY: without rumblestrip.yml, the pin's line says so.
	data, err := files.ReadIn(r.Dir, ".github/workflows/rumblestrip.yml")
	if err != nil {
		return Line{true, "the updates: Renovate runs every night, as renovate.json says"}
	}
	bot, err := updatesBot(ctx, r, data)
	if err != nil {
		return Line{false, "the updates: " + err.Error()}
	}
	return Line{true, "the updates: Renovate runs every night, as renovate.json says, and its pull requests are " + bot + "'s"}
}

// WHY: without the agent's App named, the App's line says so.
func updatesBot(ctx context.Context, r Repository, rumblestripYML []byte) (string, error) {
	bot, err := initrepo.UpdatesBot(rumblestripYML)
	if err != nil {
		return "", fmt.Errorf("%w, so the merge check runs every gate on Renovate's pull requests: delete it and run rumblestrip init", err)
	}
	var app struct {
		ClientID string `json:"client_id"`
	}
	if err := r.get(ctx, "apps/"+strings.TrimSuffix(bot, "[bot]"), &app); err != nil {
		return "", fmt.Errorf("rumblestrip.yml names %s as the updates bot, and GitHub knows no App by that name: %w", bot, err)
	}
	if agent, err := ghapp.RepoApp(r.Dir); err == nil && agent == app.ClientID {
		return "", errors.New("rumblestrip.yml names " + bot + ", the agent's App's bot, as the updates bot, so the agent's commits would skip the gates: run rumblestrip init with the updates App")
	}
	return bot, nil
}
