package proof_test

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
)

type ruleset struct {
	Target     string `json:"target"`
	Conditions struct {
		RefName struct {
			Include []string `json:"include"`
		} `json:"ref_name"`
	} `json:"conditions"`
	BypassActors []struct {
		ActorType  string `json:"actor_type"`
		BypassMode string `json:"bypass_mode"`
	} `json:"bypass_actors"`
	Rules []struct {
		Type       string          `json:"type"`
		Parameters json.RawMessage `json:"parameters"`
	} `json:"rules"`
}

// WHY: Rumblestrip isn't merged as an app (ADR 12). The agent acts as the
// owner's account, so a review it needs can't tell the two apart, and a
// bypass would skip the proofs too. A change merges through a pull request
// once ci.yml's job passes, and nobody may bypass that.
func TestRumblestripsRulesetMergesWhatCIPassedAndNoOneBypassesIt(t *testing.T) {
	parallel(t)
	var r ruleset
	readJSON(t, "../.github/ruleset.json", &r)
	if len(r.BypassActors) != 0 {
		t.Errorf("nobody may bypass Rumblestrip's ruleset: %+v", r.BypassActors)
	}
	rules := map[string]string{}
	for _, rule := range r.Rules {
		rules[rule.Type] = compactJSON(t, rule.Parameters)
	}
	want := map[string]string{
		"deletion": "", "non_fast_forward": "", "required_linear_history": "",
		"pull_request":           `{"required_approving_review_count":0,"dismiss_stale_reviews_on_push":false,"require_code_owner_review":false,"require_last_push_approval":false,"required_review_thread_resolution":false,"allowed_merge_methods":["squash"]}`,
		"required_status_checks": `{"strict_required_status_checks_policy":false,"do_not_enforce_on_create":false,"required_status_checks":[{"context":"rumblestrip","integration_id":15368}]}`,
	}
	if !maps.Equal(rules, want) {
		t.Errorf("Rumblestrip's ruleset:\n%v\nwant:\n%v", rules, want)
	}
	if !strings.Contains(readFile(t, "../.github/workflows/ci.yml"), "\n  rumblestrip:\n") {
		t.Error("ci.yml has no rumblestrip job, which the ruleset requires")
	}
}

// WHY: an app's change merges by itself once green. GitHub asks no review
// but the code owners' on the harness and keeps every approval on record;
// Rumblestrip's checks, which only GitHub Actions may report, holds the rest that
// is the owner's against the content they approved. No update rule, so
// Rumblestrip's merge job can land the change.
func TestTheAppsRulesetMergesAGreenChangeAndHoldsWhatIsTheOwners(t *testing.T) {
	parallel(t)
	var r ruleset
	readJSON(t, "../internal/initrepo/files/ruleset.json", &r)
	var types []string
	for _, rule := range r.Rules {
		types = append(types, rule.Type)
		var want []string
		switch rule.Type {
		case "pull_request":
			want = []string{`"required_approving_review_count": 0`, `"require_code_owner_review": true`, `"dismiss_stale_reviews_on_push": false`, `"require_last_push_approval": false`}
		case "required_status_checks":
			want = []string{`{ "context": "` + appCheck(t) + `", "integration_id": 15368 }`, `{ "context": "` + approvalStatus + `", "integration_id": 15368 }`}
		}
		for _, p := range want {
			if !strings.Contains(string(rule.Parameters), p) {
				t.Errorf("%s rule lacks %s", rule.Type, p)
			}
		}
	}
	if slices.Contains(types, "update") {
		t.Error("an update rule stops Rumblestrip's merge job")
	}
	for _, want := range []string{"pull_request", "required_status_checks", "non_fast_forward", "deletion"} {
		if !slices.Contains(types, want) {
			t.Errorf("the ruleset lacks a %s rule", want)
		}
	}
}

// WHY: a job of a called workflow reports its check as "<caller's job's
// name> / <its name>": a ruleset requiring the merge check's job by its
// own name waits for a check that never comes, and no change merges.
func appCheck(t *testing.T) string {
	t.Helper()
	var caller []string
	for _, body := range jobs(t, "../internal/initrepo/files/rumblestrip.yml") {
		if strings.Contains(body, "/rumblestrip-check.yml@") {
			caller = append(caller, jobName(t, body))
		}
	}
	check, ok := jobs(t, "../.github/workflows/rumblestrip-check.yml")["check"]
	if len(caller) != 1 || !ok {
		t.Fatalf("rumblestrip.yml calls the merge check from one job, its check job reports: %v", caller)
	}
	return caller[0] + " / " + jobName(t, check)
}

func jobName(t *testing.T, body string) string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^    name: (.+)$`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("a job has no name:\n%s", body)
	}
	return m[1]
}

// WHY: the ruleset requires the status by this context, and the review
// sheet's job posts it under the same one.
const approvalStatus = "Rumblestrip / Owner approval"

func TestTheTagRulesetLetsOnlyTheOwnerTagARelease(t *testing.T) {
	parallel(t)
	var r ruleset
	readJSON(t, "../internal/initrepo/files/ruleset-tags.json", &r)
	if r.Target != "tag" || !slices.Equal(r.Conditions.RefName.Include, []string{"~ALL"}) {
		t.Errorf("the ruleset must hold every tag: target %q, include %v", r.Target, r.Conditions.RefName.Include)
	}
	var types []string
	for _, rule := range r.Rules {
		types = append(types, rule.Type)
	}
	for _, want := range []string{"creation", "update", "deletion"} {
		if !slices.Contains(types, want) {
			t.Errorf("the tag ruleset lacks a %s rule", want)
		}
	}
	if len(r.BypassActors) != 1 || r.BypassActors[0].ActorType != "RepositoryRole" || r.BypassActors[0].BypassMode != "always" {
		t.Errorf("only the admin role may tag, from its own clone: %+v", r.BypassActors)
	}
}
