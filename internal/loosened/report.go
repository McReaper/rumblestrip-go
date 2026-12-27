package loosened

import (
	"fmt"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghactions"
	"github.com/McReaper/rumblestrip-go/internal/platform/plural"
)

// Lines is items as the log prints them, a line each, then how many there
// are since base. With notices, each is also a notice on the run, which
// GitHub Actions shows the owner.
func Lines(items []string, base string, notices bool) string {
	var b strings.Builder
	for _, item := range items {
		if notices {
			b.WriteString("::notice title=For the owner to read::" + ghactions.Escape(item) + "\n")
		}
		b.WriteString("  " + item + "\n")
	}
	fmt.Fprintf(&b, "rumblestrip loosened: %s since %s, for the owner to read before merging\n", plural.Count(len(items), "thing loosened", "things loosened"), base)
	return b.String()
}

// Section is items as the run's summary shows them, in Markdown.
func Section(items []string) string {
	const title = "### What the change loosens\n\n"
	if len(items) == 0 {
		return title + "The change removes or loosens no case or want, turns no check off, and leaves `ci.yml` as it was.\n\n"
	}
	var b strings.Builder
	b.WriteString(title + "Each of these may loosen what judges every app. None fails the check, since Rumblestrip's own changes move and rewrite wants. Read them before merging.\n\n")
	for _, item := range items {
		b.WriteString("- " + item + "\n")
	}
	return b.String() + "\n"
}
