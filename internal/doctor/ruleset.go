package doctor

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/initrepo"
	"github.com/McReaper/rumblestrip-go/internal/platform/files"
	"github.com/McReaper/rumblestrip-go/internal/platform/ghapi"
)

// WHY: the ruleset is what makes the checks the arbiter; a check it
// requires beyond Rumblestrip's two holds the merge, which Merge doesn't
// wait for, so GitHub refuses it.
func ruleset(ctx context.Context, r Repository) Line {
	name, want, err := initrepo.Required()
	if err != nil {
		return Line{false, "the ruleset: " + err.Error()}
	}
	id, err := rulesetID(ctx, r, name)
	if err != nil || id == 0 {
		return Line{false, "the ruleset: none named \"" + name + "\", so GitHub enforces none of Rumblestrip's rules: run rumblestrip init github --repo " + r.Name + errText(err)}
	}
	body, err := r.API.Call(ctx, ghapi.Request{Method: "GET", Path: "repos/" + r.Name + "/rulesets/" + strconv.FormatInt(id, 10)})
	if err != nil {
		return Line{false, "the ruleset: " + err.Error()}
	}
	got, err := initrepo.RequiredChecks(body)
	if err != nil {
		return Line{false, "the ruleset: " + err.Error()}
	}
	missing, extra := diff(want, got)
	switch {
	case len(missing) > 0:
		return Line{false, "the ruleset: it doesn't require " + strings.Join(missing, " and ") + ": run rumblestrip init github --repo " + r.Name}
	case len(extra) > 0 && !waits(r):
		return Line{false, "the ruleset: it also requires " + strings.Join(extra, " and ") + ", which Merge doesn't wait for, so GitHub refuses the merge while it runs: name its workflow in rumblestrip.yml's wait-for-workflow"}
	}
	return Line{true, "the ruleset: it requires " + strings.Join(got, " and ")}
}

// WHY: Check waits for the workflow rumblestrip.yml names, so a check of
// it the ruleset requires is passed before Merge asks.
func waits(r Repository) bool {
	data, err := files.ReadIn(r.Dir, ".github/workflows/rumblestrip.yml")
	return err == nil && strings.Contains(string(data), "wait-for-workflow: ")
}

func rulesetID(ctx context.Context, r Repository, name string) (int64, error) {
	var list []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	if err := r.get(ctx, "repos/"+r.Name+"/rulesets", &list); err != nil {
		return 0, err
	}
	for _, rs := range list {
		if rs.Name == name {
			return rs.ID, nil
		}
	}
	return 0, nil
}

func diff(want, got []string) (missing, extra []string) {
	for _, w := range want {
		if !slices.Contains(got, w) {
			missing = append(missing, w)
		}
	}
	for _, g := range got {
		if !slices.Contains(want, g) {
			extra = append(extra, g)
		}
	}
	return missing, extra
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return " (" + err.Error() + ")"
}
