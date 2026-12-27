package loosened_test

import (
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/loosened"
)

// WHY: the log lists each thing loosened, and with notices each is also a
// notice GitHub shows the owner, its line breaks escaped; the count says
// how many, in words.
func TestLinesListWhatALooseningChangeDoes(t *testing.T) {
	items := []string{"The case `m1` is removed.", "100% of\nthe want"}
	want := "::notice title=For the owner to read::The case `m1` is removed.\n  The case `m1` is removed.\n" +
		"::notice title=For the owner to read::100%25 of%0Athe want\n  100% of\nthe want\n" +
		"rumblestrip loosened: 2 things loosened since origin/main, for the owner to read before merging\n"
	if got := loosened.Lines(items, "origin/main", true); got != want {
		t.Errorf("Lines = %q, want %q", got, want)
	}
	if got, want := loosened.Lines(items[:1], "origin/main", false), "  The case `m1` is removed.\nrumblestrip loosened: 1 thing loosened since origin/main, for the owner to read before merging\n"; got != want {
		t.Errorf("Lines with no notices = %q, want %q", got, want)
	}
}

// WHY: the run's summary says what the change loosens, or that it loosens
// nothing.
func TestSectionSaysWhatTheChangeLoosensOrNothing(t *testing.T) {
	if got, want := loosened.Section([]string{"a", "b"}), "### What the change loosens\n\nEach of these may loosen what judges every app. None fails the check, since Rumblestrip's own changes move and rewrite wants. Read them before merging.\n\n- a\n- b\n\n"; got != want {
		t.Errorf("Section = %q, want %q", got, want)
	}
	if got, want := loosened.Section(nil), "### What the change loosens\n\nThe change removes or loosens no case or want, turns no check off, and leaves `ci.yml` as it was.\n\n"; got != want {
		t.Errorf("Section of nothing = %q, want %q", got, want)
	}
}
