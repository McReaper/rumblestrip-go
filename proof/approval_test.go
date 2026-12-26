package proof_test

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// WHY: the workflow writes, for each commit a code owner approved, its tree
// as `<blob> <path>` lines from GitHub's API, in a file named by the
// commit; this writes the same from git.
func approveHead(t *testing.T, dir, trees string) {
	t.Helper()
	tree := gitOutput(t, dir, "ls-tree", "-r", "--format=%(objectname) %(path)", "HEAD")
	if err := os.MkdirAll(trees, 0o750); err != nil {
		t.Fatal(err)
	}
	commit := strings.TrimSpace(gitOutput(t, dir, "rev-parse", "HEAD"))
	if err := os.WriteFile(filepath.Join(trees, commit), []byte(tree), 0o600); err != nil {
		t.Fatal(err)
	}
}

func gitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}

func commitFile(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "after the approval")
}

// WHY: approving the last commit only made the owner approve the same
// protected change after each push, and pushed the agent to stop asking.
// The approval holds the protected files' content, the spec's included:
// the code goes on without asking again, a spec's pull request is pushed
// again without asking (it holds nothing but the spec), and touching one
// reopens it.
func TestTheMergeCheckKeepsAnApprovalWhileTheProtectedFilesStayAsApproved(t *testing.T) {
	for name, c := range map[string]struct {
		after   map[string]string
		touched string
	}{
		"guard-protected": {map[string]string{"README.md": "notes, with more said about them\n"}, "AGENTS.md"},
		"guard-spec":      {nil, "features/notes.feature"},
	} {
		dir := changeOf(t, caseNamed(t, name))
		trees := t.TempDir()
		approveHead(t, dir, trees)
		commitFile(t, dir, c.after)
		if out, code := guardRun(t, dir, "--ci", "--approved-trees", trees); code != 0 {
			t.Errorf("%s: pushed again, the protected files as approved: exit %d, want 0\n%s", name, code, out)
		}
		commitFile(t, dir, map[string]string{c.touched: "Feature: Notes\n"})
		if out, code := guardRun(t, dir, "--ci", "--approved-trees", trees); code != 1 {
			t.Errorf("%s: %s touched after the approval: exit %d, want 1\n%s", name, c.touched, code, out)
		}
	}
}

// WHY: what the owner read on a power's line is the powers a package gains
// (#166). The infra approved to reach the network stays approved through
// a rebase onto moved code and through other code of its own. Running
// other programs from another of its files is asked again.
func TestAnApprovedPowerHoldsThroughOtherCodeAndARebaseButNotAnotherPower(t *testing.T) {
	dir := changeOf(t, caseNamed(t, "guard-capability"))
	trees := t.TempDir()
	approveHead(t, dir, trees)
	gitIn(t, dir, "checkout", "-q", "base")
	commitFile(t, dir, map[string]string{"internal/notes/internal/domain/limit.go": "package domain\n\n// MaxTitle is the longest title a note takes.\nconst MaxTitle = 200\n"})
	gitIn(t, dir, "checkout", "-q", "-")
	gitIn(t, dir, "rebase", "-q", "base")
	commitFile(t, dir, map[string]string{"internal/notes/internal/infra/limit.go": "package infra\n\n// MaxNotes is how many notes a store keeps.\nconst MaxNotes = 1000\n"})
	if out, code := guardRun(t, dir, "--ci", "--approved-trees", trees); code != 0 {
		t.Errorf("rebased onto moved code, then other code: exit %d, want 0\n%s", code, out)
	}
	commitFile(t, dir, map[string]string{"internal/notes/internal/infra/run.go": runsAProgram})
	if out, code := guardRun(t, dir, "--ci", "--approved-trees", trees); code != 1 {
		t.Errorf("running other programs after the approval: exit %d, want 1\n%s", code, out)
	}
}

const runsAProgram = `package infra

import (
	"context"
	"os/exec"
)

// Run runs a program.
func Run(ctx context.Context, name string) error {
	return exec.CommandContext(ctx, name).Run()
}
`

// WHY: the gh on the step's PATH answers GitHub's recorded JSON, the
// reviews and each commit's tree, through jq as gh's --jq does, so the
// step's filters run as on GitHub. The step's rumblestrip is the one built
// here, and its git fetches nothing.
const approvalStepFake = `mkdir -p "$RUNNER_TEMP/bin"
cat > "$RUNNER_TEMP/bin/gh" <<'GH'
#!/bin/sh
echo "gh $*" >> "$LOG"
filter= path=
while [ $# -gt 0 ]; do
  case $1 in
  --jq) filter=$2; shift ;;
  --method) shift ;;
  api) ;;
  *) path=$1 ;;
  esac
  shift
done
case $path in
*/pulls/7/reviews*) file=$REVIEWS ;;
*/git/trees/*) sha=${path##*/git/trees/}; file=$TESTDATA/tree-${sha%%[?]*}.json ;;
*) echo "gh: Not Found (HTTP 404)" >&2; exit 1 ;;
esac
if [ -n "$filter" ]; then jq -r "$filter" "$file"; else cat "$file"; fi
GH
chmod +x "$RUNNER_TEMP/bin/gh"
PATH="$RUNNER_TEMP/bin:$PATH"
rumblestrip() { "$RUMBLESTRIP" "$@"; }
git() { echo "git $*" >> "$LOG"; return 1; }
`

const (
	sandboxHead  = "574f19b362745c14c027e8df4442e26cedc1f1ca"
	sandboxOlder = "16f175afe7b564d519528664e53e840c193427bd"
)

// WHY: only the owner's latest review approves, and only the commit it
// reviewed: another member's approval counts for nothing, the owner's
// "changes requested" withdraws theirs, and an approval of an older head
// holds that commit's files, not the head. The owner's login is matched
// whatever its case. The reviews and trees are GitHub's, recorded on the
// sandbox's pull request #49, then cut down.
func TestOnlyTheOwnersLatestReviewApprovesTheCommitItReviewed(t *testing.T) {
	trees := map[string]string{
		sandboxHead:  "02f7f8a0c04d78c8841f032168499502b9ee443c features/notes.feature\na9be2e8566583e3c48b242ae58b1be2a9dcd2900 go.mod\n",
		sandboxOlder: "4dca50c1b06aa5d34770c865c9cf59296f814f37 features/notes.feature\na9be2e8566583e3c48b242ae58b1be2a9dcd2900 go.mod\n",
	}
	for _, c := range []struct{ reviews, output, tree string }{
		{"owner-approves-head", "approved=true", sandboxHead},
		{"member-approves", "approved=false", ""},
		{"owner-requests-changes", "approved=false", ""},
		{"owner-approves-older-head", "approved=false", sandboxOlder},
	} {
		got, dir, log := approvalStep(t, c.reviews)
		want := map[string]string{}
		if c.tree != "" {
			want[c.tree] = trees[c.tree]
		}
		if written := readTrees(t, dir); got != c.output || !maps.Equal(written, want) {
			t.Errorf("%s: %q, trees %q; want %q, trees %q\n%s", c.reviews, got, written, c.output, want, log)
		}
		if fetched := strings.Contains(log, "fetch -q --no-tags origin "+c.tree+"\n"); fetched != (c.tree != "") {
			t.Errorf("%s: fetched the approved commit %v\n%s", c.reviews, fetched, log)
		}
	}
}

// WHY: the step runs as the review sheet's job runs it, on the sandbox's
// head, for its owner. It returns the step's output, the directory of the
// trees it wrote and what it ran.
func approvalStep(t *testing.T, reviews string) (string, string, string) {
	t.Helper()
	testdata, err := filepath.Abs(filepath.Join("testdata", "approval"))
	if err != nil {
		t.Fatal(err)
	}
	tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "output")
	step := stepRun(t, checkWorkflow, "Which commit has the owner approved?")
	stdout, code, log := runStep(t, approvalStepFake+step, "PR=7", "HEAD="+sandboxHead, "OWNER=mcreaper", "RUMBLESTRIP="+built(t, "rumblestrip"),
		"TESTDATA="+testdata, "REVIEWS="+filepath.Join(testdata, "reviews-"+reviews+".json"), "RUNNER_TEMP="+tmp, "GITHUB_OUTPUT="+out)
	if code != 0 {
		t.Fatalf("%s: the step exits %d\n%s\n%s", reviews, code, stdout, log)
	}
	return strings.TrimSpace(readFile(t, out)), filepath.Join(tmp, "approved-trees"), log
}

func readTrees(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	trees := map[string]string{}
	for _, e := range entries {
		trees[e.Name()] = readFile(t, filepath.Join(dir, e.Name()))
	}
	return trees
}
