package guard_test

import (
	"strings"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/google/go-cmp/cmp"
)

const (
	store     = "package infra\n\n// Store keeps notes.\ntype Store struct{ n int }\n"
	moreStore = store + "\n// Add counts a note.\nfunc (s *Store) Add() { s.n++ }\n"
	getsAPage = "package infra\n\nimport \"net/http\"\n\n// Get fetches a page.\nfunc Get(url string) (*http.Response, error) { return http.Get(url) }\n"
	runsAProg = "package infra\n\nimport (\n\t\"context\"\n\t\"os/exec\"\n)\n\n// Run runs a program.\nfunc Run(ctx context.Context, name string) error { return exec.CommandContext(ctx, name).Run() }\n"
)

func power(subject string) []guard.Finding {
	return []guard.Finding{{
		Rule: "protected-capability", Criterion: "T2", File: "infra/http.go", Line: 6, Subject: "infra can now " + subject,
		Fix: "a new power over the world outside the program, so the owner approves it before merge",
	}}
}

func (r repo) head() string {
	r.t.Helper()
	return r.git("rev-parse", "HEAD")
}

// WHY: what the owner read is the sheet's line, the powers a package gains
// (#166). Other code moving keeps it approved. Another power is asked
// again, though the call the line stands at stays as approved.
func TestAPowerStaysApprovedThroughOtherCodeAndIsAskedAgainForAnother(t *testing.T) {
	r := newRepo(t)
	r.commit(map[string]string{"go.mod": "module x\n", "infra/store.go": store})
	base := r.head()
	r.commit(map[string]string{"infra/http.go": getsAPage})
	approved := guard.Approval{Base: base, Trees: r.approved()}
	r.commit(map[string]string{"infra/store.go": moreStore})
	if diff := cmp.Diff([]string{"protected-capability"}, r.covered(power("reach the network"), approved)); diff != "" {
		t.Errorf("approved to reach the network, then other code (-want +got):\n%s", diff)
	}
	r.commit(map[string]string{"infra/run.go": runsAProg})
	if got := r.covered(power("reach the network and run other programs"), approved); len(got) != 0 {
		t.Errorf("approved to reach the network, then running other programs: covered %v, want none", got)
	}
}

func TestAnApprovedCommitGitCantFindLeavesAPowerToTheFiles(t *testing.T) {
	r := newRepo(t)
	r.commit(map[string]string{"go.mod": "module x\n", "infra/store.go": store})
	base := r.head()
	r.commit(map[string]string{"infra/http.go": getsAPage})
	lost := guard.Approval{Base: base, Trees: map[string]guard.Tree{strings.Repeat("0", 40): r.tree()}}
	r.commit(map[string]string{"README.md": "notes\n"})
	if diff := cmp.Diff([]string{"protected-capability"}, r.covered(power("reach the network"), lost)); diff != "" {
		t.Errorf("the code as approved (-want +got):\n%s", diff)
	}
	r.commit(map[string]string{"infra/store.go": moreStore})
	if got := r.covered(power("reach the network"), lost); len(got) != 0 {
		t.Errorf("the code moved, the approved commit lost: covered %v, want none", got)
	}
}

func apiBreak(what string) guard.Finding {
	return guard.Finding{
		Rule: "protected-api", Criterion: "E5", File: "pkg/slug", Subject: "an incompatible change to the library's API, " + what,
		Fix: "every program that imports it breaks; the owner approves it",
	}
}

func (r repo) coveredExactly(fs []guard.Finding, a guard.Approval) []guard.Finding {
	r.t.Helper()
	a.Dir = r.dir
	got, err := guard.Covered(r.t.Context(), fs, a)
	if err != nil {
		r.t.Fatal(err)
	}
	return got
}

const (
	makeAndTrim = "package slug\n\n// Make makes a slug.\nfunc Make(s string) string { return s }\n\n// Trim trims a slug.\nfunc Trim(s string) string { return s }\n"
	trimOnly    = "package slug\n\n// Trim trims a slug.\nfunc Trim(s string) string { return s }\n"
)

// WHY: an API holds types from other packages, so a library's break is
// read again at the approved commit once the program moves.
func TestALibrarysBreakStaysApprovedWhileTheApprovedCommitHadIt(t *testing.T) {
	r := newRepo(t)
	r.commit(map[string]string{"go.mod": "module x\n", "pkg/slug/slug.go": makeAndTrim})
	base := r.head()
	r.commit(map[string]string{"pkg/slug/slug.go": trimOnly})
	approved := guard.Approval{Base: base, Trees: r.approved()}
	r.commit(map[string]string{"pkg/slug/doc.go": "// Package slug makes slugs.\npackage slug\n"})
	makeGone, trimGone := apiBreak("Make: removed"), apiBreak("Trim: removed")
	if diff := cmp.Diff([]guard.Finding{makeGone}, r.coveredExactly([]guard.Finding{makeGone}, approved)); diff != "" {
		t.Errorf("Make's removal approved, then the package's doc (-want +got):\n%s", diff)
	}
	r.commit(map[string]string{"pkg/slug/slug.go": "package slug\n"})
	if diff := cmp.Diff([]guard.Finding{makeGone}, r.coveredExactly([]guard.Finding{makeGone, trimGone}, approved)); diff != "" {
		t.Errorf("Make's removal approved, then Trim's (-want +got):\n%s", diff)
	}
}

// WHY: a library gone has no file left to compare: only a commit that
// removed it too covers its removal.
func TestALibrarysRemovalIsCoveredOnlyByACommitThatRemovedIt(t *testing.T) {
	r := newRepo(t)
	r.commit(map[string]string{"go.mod": "module x\n", "pkg/slug/slug.go": makeAndTrim})
	base := r.head()
	r.commit(map[string]string{"pkg/slug/slug.go": trimOnly})
	trimmed := guard.Approval{Base: base, Trees: r.approved()}
	r.commit(map[string]string{"x.go": "package x\n"}, "pkg/slug/slug.go")
	removed := guard.Approval{Base: base, Trees: r.approved()}
	r.commit(map[string]string{"x.go": "package x // the code goes on\n"})
	gone := []guard.Finding{apiBreak("the package is removed")}
	if got := r.covered(gone, trimmed); len(got) != 0 {
		t.Errorf("approved trimmed, then removed: covered %v, want none", got)
	}
	if diff := cmp.Diff([]string{"protected-api"}, r.covered(gone, removed)); diff != "" {
		t.Errorf("approved removed, then other code (-want +got):\n%s", diff)
	}
}

const loadsAFile = "package infra\n\nimport \"os\"\n\n// Load reads a store.\nfunc Load(name string) ([]byte, error) { return os.ReadFile(name) }\n"

// WHY: the change's own branch, off the branch it goes into.
func (r repo) branch() (trunk string) {
	r.t.Helper()
	trunk = r.git("rev-parse", "--abbrev-ref", "HEAD")
	r.git("checkout", "-q", "-b", "change")
	return trunk
}

// WHY: the branch the change goes into moves on, and the change is
// rebased onto it.
func (r repo) baseMoves(trunk string, files map[string]string) {
	r.t.Helper()
	r.git("checkout", "-q", trunk)
	r.commit(files)
	r.git("checkout", "-q", "change")
	r.git("rebase", "-q", trunk)
}

// WHY: an approved commit covers what its own sheet said, the powers its
// packages gained against its own base. A power that base had, dropped
// since and brought back by the change, is one the owner never read.
func TestAPowerTheApprovedCommitsBaseHadIsAskedOnceTheBaseDropsIt(t *testing.T) {
	r := newRepo(t)
	r.commit(map[string]string{"go.mod": "module x\n", "infra/store.go": loadsAFile})
	trunk := r.branch()
	r.commit(map[string]string{"infra/http.go": getsAPage})
	approved := guard.Approval{Base: trunk, Trees: r.approved()}
	r.baseMoves(trunk, map[string]string{"infra/store.go": store})
	if diff := cmp.Diff([]string{"protected-capability"}, r.covered(power("reach the network"), approved)); diff != "" {
		t.Errorf("rebased onto a base that no longer reads files (-want +got):\n%s", diff)
	}
	r.commit(map[string]string{"infra/load.go": loadsAFile})
	if got := r.covered(power("reach the network and read and write files"), approved); len(got) != 0 {
		t.Errorf("reading files brought back after the base dropped it: covered %v, want none", got)
	}
}

// WHY: a break the approved commit's own base couldn't show, a function
// the base gained since and the change removes, is one the owner never
// read.
func TestABreakOnlyTheMovedBaseShowsIsAskedAgain(t *testing.T) {
	r := newRepo(t)
	r.commit(map[string]string{"go.mod": "module x\n", "pkg/slug/slug.go": makeAndTrim})
	trunk := r.branch()
	r.commit(map[string]string{"pkg/slug/slug.go": trimOnly})
	approved := guard.Approval{Base: trunk, Trees: r.approved()}
	r.baseMoves(trunk, map[string]string{"pkg/slug/new.go": "package slug\n\n// New makes an empty slug.\nfunc New() string { return \"\" }\n"})
	makeGone, newGone := apiBreak("Make: removed"), apiBreak("New: removed")
	if diff := cmp.Diff([]guard.Finding{makeGone}, r.coveredExactly([]guard.Finding{makeGone}, approved)); diff != "" {
		t.Errorf("Make's removal approved, then rebased (-want +got):\n%s", diff)
	}
	r.commit(nil, "pkg/slug/new.go")
	if diff := cmp.Diff([]guard.Finding{makeGone}, r.coveredExactly([]guard.Finding{makeGone, newGone}, approved)); diff != "" {
		t.Errorf("New, which the base gained since, removed (-want +got):\n%s", diff)
	}
}
