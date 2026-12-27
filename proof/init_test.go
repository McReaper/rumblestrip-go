package proof_test

import (
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/initrepo"
)

func initFiles(t *testing.T) map[string]string {
	t.Helper()
	return initFilesAt(t, initrepo.Version{Tag: "v0.2.0", Commit: strings.Repeat("ab", 20)})
}

func initFilesAt(t *testing.T, v initrepo.Version) map[string]string {
	t.Helper()
	fs, err := initrepo.Files(initrepo.Options{Version: v, Owner: "OWNER", OwnerEmail: "1+OWNER@users.noreply.github.com", UpdatesBot: "owner-updates[bot]"})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range fs {
		out[f.Path] = string(f.Content)
	}
	return out
}

// WHY: what rumblestrip init writes is what every app's CI runs; it passes the
// workflow gates Rumblestrip holds an app's workflows to.
func TestTheCIInitWritesPassesTheWorkflowGates(t *testing.T) {
	withZizmor(t)
	dir := t.TempDir()
	fs, err := initrepo.Files(initrepo.Options{Version: initrepo.Version{Tag: "v0.2.0", Commit: strings.Repeat("ab", 20)}, Owner: "octo", OwnerEmail: "1+octo@users.noreply.github.com", UpdatesBot: "octo-updates[bot]"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := initrepo.Write(dir, fs); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "add", "-A")
	check(t, nil, findingsOf(t, "actionlint/", dir))
	check(t, nil, findingsOf(t, "zizmor/", dir))
}
