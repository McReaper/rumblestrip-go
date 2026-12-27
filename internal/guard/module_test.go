package guard_test

import (
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/google/go-cmp/cmp"
)

func TestThePlatformIsNoModule(t *testing.T) {
	for p, want := range map[string]string{
		"internal/notes/notes.go":                   "notes",
		"internal/notes/internal/add/add.go":        "notes",
		"apps/x/internal/tags/tags.go":              "tags",
		"internal/platform/op/op.go":                "",
		"internal/platform/journal/journal_test.go": "",
		"cmd/notes/main.go":                         "",
	} {
		_, got, ok := guard.Module(p)
		if got != want || ok != (want != "") {
			t.Errorf("Module(%q) = %q, %v; want %q", p, got, ok, want)
		}
	}
}

// WHY: a feature often needs the shared platform too (a new flag type for
// its arguments); counting the platform as a second module asked the
// owner to approve the split of a change that is one.
func TestAModuleAndThePlatformAreOneModuleChange(t *testing.T) {
	d := guard.Diff{Files: []guard.File{
		{Path: "internal/notes/internal/tags/tags.go", Status: 'A', Added: []guard.Line{{N: 1, Text: "package tags"}}},
		{Path: "internal/platform/op/op.go", Status: 'M', Added: []guard.Line{{N: 9, Text: "case *[]string:"}}},
	}}
	for _, f := range guard.Check(d) {
		if f.Rule == "size-modules" {
			t.Errorf("a module and the platform: %s", f.Message())
		}
	}
	d.Files = append(d.Files, guard.File{Path: "internal/tags/tags.go", Status: 'A', Added: []guard.Line{{N: 1, Text: "package tags"}}})
	if !hasRule(guard.Check(d), "size-modules") {
		t.Error("two modules passed as one")
	}
}

func hasRule(fs []guard.Finding, rule string) bool {
	for _, f := range fs {
		if f.Rule == rule {
			return true
		}
	}
	return false
}

func added(p string, n int) guard.File {
	f := guard.File{Path: p, Status: 'A'}
	for i := range n {
		f.Added = append(f.Added, guard.Line{N: i + 1, Text: "// x"})
	}
	return f
}

// WHY: Rumblestrip itself is laid out by command, not by module, and its
// cases and template are apps it judges: a change adding a case to a
// command was held as two modules, and the case's code counted as its own.
func TestRumblestripsSizeLeavesOutItsCasesTemplateAndModules(t *testing.T) {
	d := guard.Diff{Module: "github.com/McReaper/rumblestrip-go", Files: []guard.File{
		added("internal/guard/size.go", 200),
		added("internal/check/check.go", 200),
		added("proof/cases/guard-size/internal/notes/internal/big/big.go", 405),
		added("template/internal/notes/notes.go", 10),
	}}
	if fs := guard.Check(d); len(fs) != 0 {
		t.Errorf("Rumblestrip's 400 lines, its case and its template: %v", rules(fs))
	}
	d.Files = append(d.Files, added("cmd/rumblestrip/main.go", 1))
	if diff := cmp.Diff([]string{"size-lines"}, rules(guard.Check(d))); diff != "" {
		t.Errorf("Rumblestrip's 401 lines (-want +got):\n%s", diff)
	}
	d.Module = "example.com/app"
	if diff := cmp.Diff([]string{"size-lines", "size-modules"}, rules(guard.Check(d))); diff != "" {
		t.Errorf("the same change in an app (-want +got):\n%s", diff)
	}
}

// WHY: the owner reads the spec, not the code (ADR 9), so the size is
// never theirs to approve. Only CI knows a pull request's own base:
// locally, a branch holds the branches below it in its stack.
func TestTheSizeBlocksOnlyAPullRequestJudgedAgainstItsOwnBase(t *testing.T) {
	all := guard.Check(guard.Diff{Files: []guard.File{added("internal/notes/notes.go", 401)}})
	if diff := cmp.Diff([]string{"size-lines"}, rules(all)); diff != "" {
		t.Errorf("Check (-want +got):\n%s", diff)
	}
	for _, f := range all {
		if guard.NeedsApproval(f) {
			t.Errorf("%s waits for the owner", f.Rule)
		}
	}
	if got := guard.Blocking(all, false); len(got) != 0 {
		t.Errorf("locally: %v blocks", rules(got))
	}
	if diff := cmp.Diff([]string{"size-lines"}, rules(guard.Blocking(all, true))); diff != "" {
		t.Errorf("a pull request (-want +got):\n%s", diff)
	}
}

// WHY: the module's path tells Rumblestrip from an app, so renaming the
// module is the owner's call, and the sheet says what a rename to
// Rumblestrip's path lifts.
func TestRenamingTheModuleIsTheOwnersCall(t *testing.T) {
	for _, c := range []struct{ before, after, subject string }{
		{"example.com/app", "github.com/McReaper/rumblestrip-go", "the module line moves to github.com/McReaper/rumblestrip-go, Rumblestrip's own path, " +
			"and approving it lifts the size limit, since Rumblestrip judges its own size"},
		{"example.com/app", "example.com/notes", "the module line moves to example.com/notes"},
		{"example.com/app", "example.com/app", ""},
		{"example.com/app", "", ""},
	} {
		var got []string
		for _, f := range guard.Check(guard.Diff{Module: c.before, HeadModule: c.after}) {
			got = append(got, f.Rule+" "+f.File+" "+f.Subject)
		}
		var want []string
		if c.subject != "" {
			want = []string{"protected-gomod go.mod " + c.subject}
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("%q to %q (-want +got):\n%s", c.before, c.after, diff)
		}
	}
}
