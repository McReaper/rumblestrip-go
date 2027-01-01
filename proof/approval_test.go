package proof_test

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/git"
)

// WHY: the workflow writes, for each commit the owner approved, what it
// does to each file as `<change id> <path>` lines, from GitHub's diff
// against the base, in a file named by the commit; this writes the same
// from git.
func approveHead(t *testing.T, dir, edits string) {
	t.Helper()
	p, err := git.ParsePatch(gitOutput(t, dir, "diff", "--no-prefix", "base", "HEAD"))
	if err != nil {
		t.Fatal(err)
	}
	var lines strings.Builder
	for _, f := range p.Files() {
		lines.WriteString(git.ChangeID(p.Gone[f], p.Added[f]) + " " + f + "\n")
	}
	if err := os.MkdirAll(edits, 0o750); err != nil {
		t.Fatal(err)
	}
	commit := strings.TrimSpace(gitOutput(t, dir, "rev-parse", "HEAD"))
	if err := os.WriteFile(filepath.Join(edits, commit), []byte(lines.String()), 0o600); err != nil {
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
// review prints, given what the commits they approved do to each file.
func approvalOf(t *testing.T, dir, edits string) string {
	t.Helper()
	out, code := runRumblestrip(t, dir, "review", "--base", "base", "--approval", "--approved-edits", edits)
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
		edits := t.TempDir()
		approveHead(t, dir, edits)
		commitFile(t, dir, c.after)
		if got := approvalOf(t, dir, edits); got != "approved" {
			t.Errorf("%s: pushed again, the protected files as approved: %s, want approved", name, got)
		}
		commitFile(t, dir, map[string]string{c.touched: "Feature: Notes\n"})
		if got := approvalOf(t, dir, edits); got != "waiting" {
			t.Errorf("%s: %s touched after the approval: %s, want waiting", name, c.touched, got)
		}
	}
}

// WHY: an approval holds the change the owner read. A rebase onto a base
// that changed other files keeps it. A branch that undoes what the base
// changed in a protected file since, a conflict resolved the agent's way,
// waits for the owner again (#292).
func TestAnApprovalHoldsTheChangeTheOwnerRead(t *testing.T) {
	parallel(t)
	dir := changeOf(t, caseNamed(t, "guard-protected"))
	edits := t.TempDir()
	approveHead(t, dir, edits)
	agents := readFile(t, filepath.Join(dir, "AGENTS.md"))
	gitIn(t, dir, "checkout", "-q", "base")
	commitFile(t, dir, map[string]string{"README.md": "notes, from the base\n"})
	gitIn(t, dir, "checkout", "-q", "-")
	gitIn(t, dir, "rebase", "-q", "base")
	if got := approvalOf(t, dir, edits); got != "approved" {
		t.Errorf("rebased onto a base that changed another file: %s, want approved", got)
	}
	gitIn(t, dir, "checkout", "-q", "base")
	commitFile(t, dir, map[string]string{"AGENTS.md": gitOutput(t, dir, "show", "base:AGENTS.md") + "\nFrom the base.\n"})
	gitIn(t, dir, "checkout", "-q", "-")
	gitIn(t, dir, "reset", "-q", "--hard", "base")
	commitFile(t, dir, map[string]string{"AGENTS.md": agents})
	if got := approvalOf(t, dir, edits); got != "waiting" {
		t.Errorf("the base's change to AGENTS.md undone by the branch: %s, want waiting", got)
	}
}

// WHY: a power is read from the whole program, which any push changes:
// only an approval of the head covers it, so a push asks again.
func TestAnApprovedPowerIsAskedAgainAfterAPush(t *testing.T) {
	parallel(t)
	dir := changeOf(t, caseNamed(t, "guard-capability"))
	edits := t.TempDir()
	approveHead(t, dir, edits)
	commitFile(t, dir, map[string]string{"internal/notes/internal/infra/limit.go": "package infra\n\n// MaxNotes is how many notes a store keeps.\nconst MaxNotes = 1000\n"})
	if got := approvalOf(t, dir, edits); got != "waiting" {
		t.Errorf("other code after the approval: %s, want waiting", got)
	}
}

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
// requested" withdraws theirs. Each approved commit's edits stay
// approved, an older head's included, but only an approval of the head
// approves the head. A commit GitHub no longer gives, its 404, approves
// nothing, and the step goes on. The owner's login is matched whatever its
// case. The reviews and the diffs are GitHub's, recorded on the sandbox's
// pull request #49, then cut down.
func TestOnlyTheOwnersApprovalsSinceTheyLastRequestedChangesCount(t *testing.T) {
	parallel(t)
	// WHY: both commits make the same change to the feature, which has one
	// id however GitHub's hunks around it differ.
	feature := "915d00199c51fcf1c26a2c610307d2173f4dc93b48f580c7823d5a0a657d722e features/notes.feature\n"
	edits := map[string]string{sandboxHead: feature, sandboxOlder: feature}
	for _, c := range []struct {
		reviews, output string
		edits           []string
	}{
		{"owner-approves-head", "approved=true", []string{sandboxOlder, sandboxHead}},
		{"member-approves", "approved=false", nil},
		{"owner-requests-changes", "approved=false", nil},
		{"owner-approves-older-head", "approved=false", []string{sandboxOlder}},
		{"owner-approves-a-lost-commit", "approved=true", []string{sandboxHead}},
	} {
		got, dir, log := approvalStep(t, c.reviews)
		want := map[string]string{}
		for _, sha := range c.edits {
			want[sha] = edits[sha]
		}
		if written := readEdits(t, dir); got != c.output || !maps.Equal(written, want) {
			t.Errorf("%s: %q, edits %q; want %q, edits %q\n%s", c.reviews, got, written, c.output, want, log)
		}
	}
}

// WHY: the run's log says what a commit GitHub no longer gives approves no
// longer.
func TestAnApprovedCommitGitHubLostApprovesNothing(t *testing.T) {
	parallel(t)
	_, _, log := approvalStep(t, "owner-approves-a-lost-commit")
	if !strings.Contains(log, "::notice::GitHub gives no diff of approved commit "+sandboxLost+": what it approved holds no longer") {
		t.Errorf("the step doesn't say the lost commit's files approve nothing:\n%s", log)
	}
}

// WHY: only GitHub's 404 says a commit is gone. A diff GitHub fails to
// give otherwise stops the step: the job never posts the owner's approval
// as withdrawn because a call failed.
func TestAFailedDiffStopsTheApprovalStep(t *testing.T) {
	parallel(t)
	gh := fakeGitHub(t,
		route{"GET repos/o/r/pulls/7/reviews?*", []string{readFile(t, filepath.Join("testdata", "approval", "reviews-owner-approves-head.json"))}},
		route{"GET repos/o/r/compare/*", []string{httpError(403, "Resource not accessible by integration")}},
	)
	step := stepRun(t, checkWorkflow, "Which commits has the owner approved?")
	out := filepath.Join(t.TempDir(), "output")
	stdout, code, _ := runStep(t, step.with(approvalStepFake, gh), "PR=7", "HEAD="+sandboxHead, "BASE=main", "OWNER=mcreaper",
		"RUMBLESTRIP="+built(t), "GITHUB_OUTPUT="+out)
	if _, err := os.Stat(out); code == 0 || err == nil || !strings.Contains(stdout, "Resource not accessible by integration (HTTP 403)") {
		t.Errorf("exit %d, output written %v; want the step to stop, with GitHub's words:\n%s", code, err == nil, stdout)
	}
}

// WHY: the step runs as the review sheet's job runs it, on the sandbox's
// head, for its owner, with only what its env reads from the event. GitHub
// answers with the reviews and the diffs recorded on the sandbox, and with
// a 404 for a commit it lost. It returns the step's output, the directory
// of the edits it wrote, and what it printed and ran.
func approvalStep(t *testing.T, reviews string) (string, string, string) {
	t.Helper()
	recorded := func(name string) []string {
		return []string{readFile(t, filepath.Join("testdata", "approval", name+".json"))}
	}
	gh := fakeGitHub(t,
		route{"GET repos/o/r/pulls/7/reviews?*", recorded("reviews-" + reviews)},
		route{"GET repos/o/r/compare/main..." + sandboxHead, recorded("compare-" + sandboxHead)},
		route{"GET repos/o/r/compare/main..." + sandboxOlder, recorded("compare-" + sandboxOlder)},
		route{"GET repos/o/r/compare/*", []string{httpError(404, "Not Found")}},
	)
	step := stepRun(t, checkWorkflow, "Which commits has the owner approved?")
	env := step.from(t, map[string]string{
		"github.token": "x", "github.repository": "o/r", "github.event.pull_request.number": "7",
		"github.event.pull_request.head.sha": sandboxHead, "github.event.pull_request.base.ref": "main", "inputs.owner": "mcreaper",
	})
	tmp, out := t.TempDir(), filepath.Join(t.TempDir(), "output")
	stdout, code, log := runStep(t, step.with(approvalStepFake, gh), append(env, "RUMBLESTRIP="+built(t), "RUNNER_TEMP="+tmp, "GITHUB_OUTPUT="+out)...)
	if code != 0 {
		t.Fatalf("%s: the step exits %d\n%s\n%s", reviews, code, stdout, log)
	}
	return strings.TrimSpace(readFile(t, out)), filepath.Join(tmp, "approved-edits"), stdout + log
}

func readEdits(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	edits := map[string]string{}
	for _, e := range entries {
		edits[e.Name()] = readFile(t, filepath.Join(dir, e.Name()))
	}
	return edits
}
