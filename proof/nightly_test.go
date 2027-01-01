package proof_test

import (
	"strings"
	"testing"
)

// WHY: a pull request fails only on the lines it changes, so each night
// every gate judges the whole code of the default branch (ADR 15). The
// caller runs on a schedule, passes no secret, and grants its job the code
// to read and the token that names Rumblestrip's commit. The workflow runs
// rumblestrip check, whole, in Rumblestrip's image, and fails on a finding.
func TestTheAppsNightlyRunJudgesTheWholeCode(t *testing.T) {
	parallel(t)
	caller := "../internal/initrepo/files/rumblestrip-nightly.yml"
	on, js, _ := strings.Cut(readFile(t, caller), "\njobs:\n")
	if !strings.Contains(on, "\n  schedule:\n") || strings.Contains(on, "pull_request") || !strings.Contains(on, "\npermissions: {}\n") {
		t.Errorf("%s runs on more than a schedule, or grants something to all:\n%s", caller, on)
	}
	uses := "uses: McReaper/rumblestrip-go/.github/workflows/rumblestrip-nightly.yml@{{.Commit}} # {{.Tag}}\n"
	if !strings.Contains(js, uses) || strings.Contains(js, "secrets") || !strings.HasSuffix(js, "    permissions:\n      contents: read\n      id-token: write\n") {
		t.Errorf("%s doesn't call the nightly workflow at the pin with the code to read alone:\n%s", caller, js)
	}
	check := jobs(t, "../.github/workflows/rumblestrip-nightly.yml")["check"]
	for _, want := range []string{
		"image: ghcr.io/mcreaper/rumblestrip:sha-${{ needs.version.outputs.rumblestrip }}\n",
		"      contents: read\n",
		"rumblestrip check --github\n",
	} {
		if !strings.Contains(check, want) {
			t.Errorf("the nightly workflow's check job lacks %q:\n%s", want, check)
		}
	}
	if strings.Contains(check, "--pull-request") || strings.Contains(check, "--only") {
		t.Errorf("the nightly run judges less than the whole code:\n%s", check)
	}
}
