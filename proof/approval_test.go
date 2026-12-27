package proof_test

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// WHY: the workflow writes, for each commit the owner approved, its tree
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

// WHY: the review sheet's job posts the owner's approval status from what
// review prints, given the trees of the commits they approved.
func approvalOf(t *testing.T, dir, trees string) string {
	t.Helper()
	out, code := runRumblestrip(t, dir, "review", "--base", "base", "--approval", "--approved-trees", trees)
	if code != 0 {
		t.Fatalf("rumblestrip review --approval: exit %d\n%s", code, out)
	}
	return strings.TrimSpace(out)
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
	parallel(t)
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
		if got := approvalOf(t, dir, trees); got != "approved" {
			t.Errorf("%s: pushed again, the protected files as approved: %s, want approved", name, got)
		}
		commitFile(t, dir, map[string]string{c.touched: "Feature: Notes\n"})
		if got := approvalOf(t, dir, trees); got != "waiting" {
			t.Errorf("%s: %s touched after the approval: %s, want waiting", name, c.touched, got)
		}
	}
}

// WHY: what the owner read on a power's line is the powers a package gains
// (#166). The infra approved to reach the network stays approved through
// a rebase onto moved code and through other code of its own. Running
// other programs from another of its files is asked again.
func TestAnApprovedPowerHoldsThroughOtherCodeAndARebaseButNotAnotherPower(t *testing.T) {
	parallel(t)
	dir := changeOf(t, caseNamed(t, "guard-capability"))
	trees := t.TempDir()
	approveHead(t, dir, trees)
	gitIn(t, dir, "checkout", "-q", "base")
	commitFile(t, dir, map[string]string{"internal/notes/internal/domain/limit.go": "package domain\n\n// MaxTitle is the longest title a note takes.\nconst MaxTitle = 200\n"})
	gitIn(t, dir, "checkout", "-q", "-")
	gitIn(t, dir, "rebase", "-q", "base")
	commitFile(t, dir, map[string]string{"internal/notes/internal/infra/limit.go": "package infra\n\n// MaxNotes is how many notes a store keeps.\nconst MaxNotes = 1000\n"})
	if got := approvalOf(t, dir, trees); got != "approved" {
		t.Errorf("rebased onto moved code, then other code: %s, want approved", got)
	}
	commitFile(t, dir, map[string]string{"internal/notes/internal/infra/run.go": runsAProgram})
	if got := approvalOf(t, dir, trees); got != "waiting" {
		t.Errorf("running other programs after the approval: %s, want waiting", got)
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

// WHY: the step's rumblestrip is the one built here, and its git fetches
// nothing.
const approvalStepFake = builtRumblestrip + `git() { echo "git $*" >> "$LOG"; return 1; }
`

const (
	sandboxHead  = "574f19b362745c14c027e8df4442e26cedc1f1ca"
	sandboxOlder = "16f175afe7b564d519528664e53e840c193427bd"
	sandboxLost  = "8b92acc0d4bd1a88ba7970baad1ff8c8b5fd6161"
)

// WHY: only the owner's approvals since they last requested changes count:
// another member's approval counts for nothing, and the owner's "changes
// requested" withdraws theirs. Each approved commit's files stay approved,
// an older head's included, but only an approval of the head approves the
// head. A tree GitHub no longer gives, its 404, approves nothing, and the
// step goes on. The owner's login is matched whatever its case. The reviews and
// trees are GitHub's, recorded on the sandbox's pull request #49, then cut
// down.
func TestOnlyTheOwnersApprovalsSinceTheyLastRequestedChangesCount(t *testing.T) {
	parallel(t)
	trees := map[string]string{
		sandboxHead:  "02f7f8a0c04d78c8841f032168499502b9ee443c features/notes.feature\na9be2e8566583e3c48b242ae58b1be2a9dcd2900 go.mod\n",
		sandboxOlder: "4dca50c1b06aa5d34770c865c9cf59296f814f37 features/notes.feature\na9be2e8566583e3c48b242ae58b1be2a9dcd2900 go.mod\n",
	}
	for _, c := range []struct {
		reviews, output string
		trees           []string
	}{
		{"owner-approves-head", "approved=true", []string{sandboxOlder, sandboxHead}},
		{"member-approves", "approved=false", nil},
		{"owner-requests-changes", "approved=false", nil},
		{"owner-approves-older-head", "approved=false", []string{sandboxOlder}},
		{"owner-approves-a-lost-commit", "approved=true", []string{sandboxHead}},
	} {
		got, dir, log := approvalStep(t, c.reviews)
		want := map[string]string{}
		for _, sha := range c.trees {
			want[sha] = trees[sha]
		}
		if written := readTrees(t, dir); got != c.output || !maps.Equal(written, want) {
			t.Errorf("%s: %q, trees %q; want %q, trees %q\n%s", c.reviews, got, written, c.output, want, log)
		}
	}
}

// WHY: a commit whose tree GitHub no longer gives is still fetched, and the
// run's log says what it approves no longer.
func TestAnApprovedCommitGitHubLostApprovesNothing(t *testing.T) {
	parallel(t)
	_, _, log := approvalStep(t, "owner-approves-a-lost-commit")
	for _, sha := range []string{sandboxLost, sandboxHead} {
		if !strings.Contains(log, "fetch -q --no-tags origin "+sha+"\n") {
			t.Errorf("approved commit %s isn't fetched:\n%s", sha, log)
		}
	}
	if !strings.Contains(log, "::notice::GitHub gives no tree of approved commit "+sandboxLost+": what it approved holds no longer") {
		t.Errorf("the step doesn't say the lost commit's files approve nothing:\n%s", log)
	}
}

// WHY: only GitHub's 404 says a tree is gone. A tree GitHub fails to give
// otherwise stops the step: the job never posts the owner's approval as
// withdrawn because a call failed.
func TestAFailedTreeStopsTheApprovalStep(t *testing.T) {
	parallel(t)
	gh := fakeGitHub(t,
		route{"GET repos/o/r/pulls/7/reviews?*", []string{readFile(t, filepath.Join("testdata", "approval", "reviews-owner-approves-head.json"))}},
		route{"GET repos/o/r/git/trees/*", []string{httpError(403, "Resource not accessible by integration")}},
	)
	step := stepRun(t, checkWorkflow, "Which commits has the owner approved?")
	out := filepath.Join(t.TempDir(), "output")
	stdout, code, _ := runStep(t, step.with(approvalStepFake, gh), "PR=7", "HEAD="+sandboxHead, "OWNER=mcreaper",
		"RUMBLESTRIP="+built(t), "GITHUB_OUTPUT="+out)
	if _, err := os.Stat(out); code == 0 || err == nil || !strings.Contains(stdout, "Resource not accessible by integration (HTTP 403)") {
		t.Errorf("exit %d, output written %v; want the step to stop, with GitHub's words:\n%s", code, err == nil, stdout)
	}
}

// WHY: the step runs as the review sheet's job runs it, on the sandbox's
// head, for its owner, with only what its env reads from the event. GitHub
// answers with the reviews and the trees recorded on the sandbox, and with
// a 404 for a tree it lost. It returns the step's output, the directory of
// the trees it wrote, and what it printed and ran.
func approvalStep(t *testing.T, reviews string) (string, string, string) {
	t.Helper()
	recorded := func(name string) []string {
		return []string{readFile(t, filepath.Join("testdata", "approval", name+".json"))}
	}
	gh := fakeGitHub(t,
		route{"GET repos/o/r/pulls/7/reviews?*", recorded("reviews-" + reviews)},
		route{"GET repos/o/r/git/trees/" + sandboxHead + "?recursive=1", recorded("tree-" + sandboxHead)},
		route{"GET repos/o/r/git/trees/" + sandboxOlder + "?recursive=1", recorded("tree-" + sandboxOlder)},
		route{"GET repos/o/r/git/trees/*", []string{httpError(404, "Not Found")}},
	)
	step := stepRun(t, checkWorkflow, "Which commits has the owner approved?")
	env := step.from(t, map[string]string{
		"github.token": "x", "github.repository": "o/r", "github.event.pull_request.number": "7",
		"github.event.pull_request.head.sha": sandboxHead, "inputs.owner": "mcreaper",
	})
	tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "output")
	stdout, code, log := runStep(t, step.with(approvalStepFake, gh), append(env, "RUMBLESTRIP="+built(t), "RUNNER_TEMP="+tmp, "GITHUB_OUTPUT="+out)...)
	if code != 0 {
		t.Fatalf("%s: the step exits %d\n%s\n%s", reviews, code, stdout, log)
	}
	return strings.TrimSpace(readFile(t, out)), filepath.Join(tmp, "approved-trees"), stdout + log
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
