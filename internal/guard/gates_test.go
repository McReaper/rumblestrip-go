package guard_test

import (
	"fmt"
	"maps"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/google/go-cmp/cmp"
)

const gates = ".rumblestrip/gates.json"

func gateFindings(t *testing.T, r repo) []string {
	t.Helper()
	_, fs, err := guard.Run(t.Context(), guard.Change{Dir: r.dir, Base: "base"})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range fs {
		if !guard.NeedsApproval(f) {
			t.Errorf("a change to the gates breaks a rule: %+v", f)
		}
		out = append(out, fmt.Sprintf("%s %s:%d %s", f.Rule, f.File, f.Line, f.Subject))
	}
	return out
}

// WHY: the owner asks the agent to turn a gate off or back on, and reads
// the sheet, not the file: it names each gate the change moves and the
// reason the file gives, and the change waits for the owner.
func TestAChangeToTheGatesSaysWhichGoesOffOrBackOnAndWhy(t *testing.T) {
	r := newRepo(t)
	r.commit(map[string]string{gates: `{"off": {"mutate": "Few tests yet.", "sweep": "Old code.", "nilaway": "A library."}}` + "\n"})
	r.git("branch", "base")
	r.commit(map[string]string{gates: "{\n  \"off\": {\n    \"go-arch-lint\": \"Laid out by command: no slices.\",\n    \"nilaway\": \"A library.\",\n    \"sweep\": \"Old code, kept.\"\n  }\n}\n"})
	want := []string{
		"protected-gates .rumblestrip/gates.json:3 the `go-arch-lint` check turns off, because `Laid out by command: no slices.`",
		"protected-gates .rumblestrip/gates.json:0 the `mutate` check turns back on",
		"protected-gates .rumblestrip/gates.json:5 the `sweep` check stays off, now because `Old code, kept.`",
	}
	if diff := cmp.Diff(want, gateFindings(t, r)); diff != "" {
		t.Errorf("findings (-want +got):\n%s", diff)
	}
}

// WHY: a file added turns its gates off, and a file deleted turns them
// back on. A change that moves no gate, or a file that isn't JSON, names
// none, and is still the owner's.
func TestAChangeToTheGatesThatMovesNoneIsStillTheOwners(t *testing.T) {
	sweepOff := map[string]string{gates: `{"off": {"sweep": "Old code."}}` + "\n"}
	changed := []string{"protected-harness .rumblestrip/gates.json:0 the checks the owner turned off changed"}
	for name, c := range map[string]struct {
		before, after map[string]string
		deleted       []string
		want          []string
	}{
		"added":       {after: sweepOff, want: []string{"protected-gates .rumblestrip/gates.json:1 the `sweep` check turns off, because `Old code.`"}},
		"deleted":     {before: sweepOff, deleted: []string{gates}, want: []string{"protected-gates .rumblestrip/gates.json:0 the `sweep` check turns back on"}},
		"reformatted": {before: sweepOff, after: map[string]string{gates: "{\"off\": {\n  \"sweep\": \"Old code.\"\n}}\n"}, want: changed},
		"not JSON":    {before: sweepOff, after: map[string]string{gates: "{\"off\": {\"sweep\": }}\n"}, want: changed},
	} {
		r := newRepo(t)
		base := map[string]string{"README.md": "An app.\n"}
		maps.Copy(base, c.before)
		r.commit(base)
		r.git("branch", "base")
		r.commit(c.after, c.deleted...)
		if diff := cmp.Diff(c.want, gateFindings(t, r)); diff != "" {
			t.Errorf("%s: findings (-want +got):\n%s", name, diff)
		}
	}
}
