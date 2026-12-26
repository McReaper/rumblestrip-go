package initrepo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapp"
	"github.com/McReaper/rumblestrip-go/internal/platform/run"
)

// Request is one call to GitHub's REST API.
type Request = ghapi.Request

// API calls GitHub's REST API, here as the owner.
type API = ghapi.API

// Secret is one of a repository's secrets, and what reads it: Actions.
type Secret struct {
	Repo  string
	Name  string
	For   string
	Value []byte
}

// Owner acts on a repository as its owner: its API and its secrets.
type Owner interface {
	API
	SetSecret(ctx context.Context, s Secret) error
}

// GH calls GitHub's API through gh, as whoever gh is logged in as, and sets
// a repository's secrets.
type GH struct {
	ghapi.GH
}

// SetSecret runs gh secret set with the value on its standard input, so
// that no command line carries it.
func (GH) SetSecret(ctx context.Context, s Secret) error {
	res, err := run.Run(ctx, run.Cmd{
		Dir:   ".",
		Argv:  []string{"gh", "secret", "set", s.Name, "--repo", s.Repo, "--app", s.For},
		Stdin: bytes.NewReader(s.Value),
	})
	if err != nil {
		return err
	}
	if res.Code != 0 {
		return fmt.Errorf("gh secret set %s --app %s: %s", s.Name, s.For, strings.TrimSpace(string(res.Stderr)))
	}
	return nil
}

// Protect makes Rumblestrip the arbiter of repo ("owner/name"): the default
// branch's ruleset and the tags', each created, or updated to Rumblestrip's;
// merged branches deleted, squash merges allowed, and a pull request behind
// its base offered the Update branch button; releases immutable.
//
// WHY: an update's pull request that fails on what main held reruns only
// once its branch moves onto the fixed main, and the button is the owner's
// one click for it.
// It returns what it did, a line each.
func Protect(ctx context.Context, api API, repo string) ([]string, error) {
	existing, err := rulesets(ctx, api, repo)
	if err != nil {
		return nil, err
	}
	var done []string
	for _, name := range []string{"ruleset.json", "ruleset-tags.json"} {
		line, err := applyRuleset(ctx, api, rulesetCall{repo, name, existing})
		if err != nil {
			return done, err
		}
		done = append(done, line)
	}
	settings := []byte(`{"delete_branch_on_merge": true, "allow_squash_merge": true, "allow_update_branch": true}`)
	if _, err := api.Call(ctx, Request{Method: "PATCH", Path: "repos/" + repo, Body: settings}); err != nil {
		return done, err
	}
	done = append(done, "merged branches deleted, squash merges allowed, branches behind their base can be updated", pushProtection(ctx, api, repo))
	if _, err := api.Call(ctx, Request{Method: "PUT", Path: "repos/" + repo + "/immutable-releases"}); err != nil {
		return done, err
	}
	return append(done, "releases immutable"), nil
}

// WHY: gitleaks checks the agent's commits on the owner's machine and in
// the gates; a push from anywhere else reaches GitHub unchecked until its
// pull request runs. GitHub refuses it at the push, free on a public
// repository; a private one needs GitHub Secret Protection, and init goes
// on without it.
func pushProtection(ctx context.Context, api API, repo string) string {
	body := []byte(`{"security_and_analysis": {"secret_scanning": {"status": "enabled"}, "secret_scanning_push_protection": {"status": "enabled"}}}`)
	if _, err := api.Call(ctx, Request{Method: "PATCH", Path: "repos/" + repo, Body: body}); err != nil {
		return "pushes holding a secret not refused by GitHub, which a private repository needs GitHub Secret Protection for: gitleaks still holds (" + err.Error() + ")"
	}
	return "pushes holding a known secret refused"
}

// Pushed says whether the default branch of repo ("owner/name") holds
// Rumblestrip's workflow: a commit there touched it.
func Pushed(ctx context.Context, api API, repo string) (bool, error) {
	out, err := api.Call(ctx, Request{Method: "GET", Path: "repos/" + repo + "/commits?path=.github/workflows/rumblestrip.yml&per_page=1"})
	if err != nil {
		return false, fmt.Errorf("rumblestrip init: is Rumblestrip's workflow on the default branch of %s? %w", repo, err)
	}
	var commits []json.RawMessage
	if err := json.Unmarshal(out, &commits); err != nil {
		return false, fmt.Errorf("rumblestrip init: the commits of %s: %w", repo, err)
	}
	return len(commits) > 0, nil
}

func rulesets(ctx context.Context, api API, repo string) (map[string]int64, error) {
	out, err := api.Call(ctx, Request{Method: "GET", Path: "repos/" + repo + "/rulesets"})
	if err != nil {
		return nil, err
	}
	var list []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, fmt.Errorf("rumblestrip init: the rulesets of %s: %w", repo, err)
	}
	byName := map[string]int64{}
	for _, r := range list {
		byName[r.Name] = r.ID
	}
	return byName, nil
}

type rulesetCall struct {
	repo     string
	file     string
	existing map[string]int64
}

func applyRuleset(ctx context.Context, api API, c rulesetCall) (string, error) {
	body, err := files.ReadFile("files/" + c.file)
	if err != nil {
		return "", fmt.Errorf("rumblestrip init: %w", err)
	}
	var r struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return "", fmt.Errorf("rumblestrip init: %s: %w", c.file, err)
	}
	req := Request{Method: "POST", Path: "repos/" + c.repo + "/rulesets", Body: body}
	verb := "created"
	if id, ok := c.existing[r.Name]; ok {
		req = Request{Method: "PUT", Path: fmt.Sprintf("repos/%s/rulesets/%d", c.repo, id), Body: body}
		verb = "updated to Rumblestrip's"
	}
	if _, err := api.Call(ctx, req); err != nil {
		return "", err
	}
	return fmt.Sprintf("ruleset %q %s", r.Name, verb), nil
}

// InstalledApp is a GitHub App installed on a repository: its Client ID,
// its private key, and its installation on the repository, as GitHub
// reports it.
type InstalledApp struct {
	Repo         string
	ClientID     string
	Key          []byte
	Installation ghapp.Installation
}

// GiveApp makes app the one repo's merge job merges as: its Client ID and
// key become the secrets RUMBLESTRIP_APP_CLIENT_ID and RUMBLESTRIP_APP_KEY.
// It refuses an App that may not write the repository's contents and pull
// requests.
func GiveApp(ctx context.Context, owner Owner, app InstalledApp) ([]string, error) {
	lines, err := give(ctx, owner, grant{
		app:     app,
		what:    "the App",
		needs:   map[string]string{"contents": "write", "pull_requests": "write"},
		secrets: [2]string{"RUMBLESTRIP_APP_CLIENT_ID", "RUMBLESTRIP_APP_KEY"},
		done:    "the merge job merges as the App (the secrets RUMBLESTRIP_APP_CLIENT_ID and RUMBLESTRIP_APP_KEY)",
	})
	if err != nil {
		return nil, err
	}
	return lines, forgetDependabotCopies(ctx, owner, app.Repo)
}

// WHY: init once copied the App's secrets for Dependabot, whose pull
// requests Renovate's replace: no copy of the key stays where nothing
// reads it.
func forgetDependabotCopies(ctx context.Context, api API, repo string) error {
	for _, name := range []string{"RUMBLESTRIP_APP_CLIENT_ID", "RUMBLESTRIP_APP_KEY"} {
		_, err := api.Call(ctx, Request{Method: "DELETE", Path: "repos/" + repo + "/dependabot/secrets/" + name})
		if e, ok := errors.AsType[*ghapi.HTTPError](err); ok && e.Status == http.StatusNotFound {
			continue
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// GiveUpdatesApp makes app the one Renovate runs as on repo, every night:
// its Client ID and key become the secrets RENOVATE_APP_CLIENT_ID and
// RENOVATE_APP_KEY. It refuses an App without each permission
// rumblestrip-renovate.yml asks its token for, which GitHub would refuse
// at night.
func GiveUpdatesApp(ctx context.Context, owner Owner, app InstalledApp) ([]string, error) {
	return give(ctx, owner, grant{
		app:  app,
		what: "the updates App",
		needs: map[string]string{
			"contents": "write", "pull_requests": "write", "workflows": "write", "issues": "write",
			"checks": "write", "statuses": "write", "administration": "read", "vulnerability_alerts": "read",
		},
		secrets: [2]string{"RENOVATE_APP_CLIENT_ID", "RENOVATE_APP_KEY"},
		done:    "Renovate runs as the updates App (the secrets RENOVATE_APP_CLIENT_ID and RENOVATE_APP_KEY)",
	})
}

// WHY: both Apps are given alike: their permissions checked first, so a
// repository never gets the secrets of an App that can't do its work.
type grant struct {
	app     InstalledApp
	what    string
	needs   map[string]string
	secrets [2]string
	done    string
}

func give(ctx context.Context, owner Owner, g grant) ([]string, error) {
	var missing []string
	for _, p := range slices.Sorted(maps.Keys(g.needs)) {
		if !allows(g.app.Installation.Permissions[p], g.needs[p]) {
			missing = append(missing, g.needs[p]+" "+p)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("rumblestrip init: %s may not %s on %s: give it that in its settings, then accept it on its installation", g.what, strings.Join(missing, " and "), g.app.Repo)
	}
	for _, s := range []Secret{
		{g.app.Repo, g.secrets[0], "actions", []byte(g.app.ClientID)},
		{g.app.Repo, g.secrets[1], "actions", g.app.Key},
	} {
		if err := owner.SetSecret(ctx, s); err != nil {
			return nil, err
		}
	}
	return []string{g.done}, nil
}

// WHY: a permission an App may write, it may read.
func allows(has, needs string) bool {
	return has == needs || has == "write" && needs == "read"
}
