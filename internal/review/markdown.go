package review

import (
	"fmt"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/spec"
)

// Marker starts every sheet, so a CI job can find and update its own
// comment on the pull request.
const Marker = "<!-- rumblestrip -->"

// StatusStart and StatusEnd hold the sheet's status line: the jobs that
// run after the sheet's, the check and the merge, rewrite what is between
// them as the pull request moves on.
const (
	StatusStart = "<!-- rumblestrip status -->"
	StatusEnd   = "<!-- /rumblestrip status -->"
)

// Repository is Rumblestrip's home, which the sheet's footer links to.
const Repository = "https://github.com/McReaper/rumblestrip-go"

func words(k spec.ChangeKind) string {
	if k == spec.Disabled {
		return "disabled: tagged `@wip`, it stops running"
	}
	return string(k)
}

// Status is the sheet's first line while the gates run: where the owner's
// approval stands.
func (s Sheet) Status() string {
	switch s.State {
	case Waiting:
		return "⏳ The checks are running. **Waiting for you:** read what is below, then approve the pull request."
	case Approved:
		return "⏳ The checks are running. You approved what is yours: Rumblestrip merges it once they pass."
	case NothingToApprove:
	}
	return "⏳ The checks are running. Nothing for you: Rumblestrip merges it once they pass."
}

// Markdown writes the sheet for a pull request comment; version is the
// Rumblestrip's release, empty when unknown.
func (s Sheet) Markdown(version string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n%s\n%s\n%s\n", Marker, StatusStart, s.Status(), StatusEnd)
	if !s.Empty() {
		b.WriteString("\n## For you\n")
	}
	if len(s.Spec) > 0 {
		b.WriteString("\n**The spec.** Read these scenarios in the pull request's files:\n\n")
		for _, c := range s.Spec {
			fmt.Fprintf(&b, "- %s, %s (`%s:%d`)\n", c.Name, words(c.Kind), c.File, c.Line)
		}
	}
	list(&b, "\n**Also yours to approve:**\n\n", s.Approval)
	if len(s.Spec)+len(s.Approval) > 0 {
		b.WriteString("\nApproving the pull request approves these; touch one again and it needs approving again.\n")
	}
	list(&b, "\n**For your information**, nothing to approve:\n\n", s.Info)
	fmt.Fprintf(&b, "\n<sub>%s</sub>\n", strings.TrimSpace("[Rumblestrip]("+Repository+") "+version))
	return b.String()
}

func list(b *strings.Builder, title string, items []Item) {
	if len(items) == 0 {
		return
	}
	b.WriteString(title)
	for _, g := range grouped(items) {
		fmt.Fprintf(b, "- %s (%s)\n", g.text, strings.Join(g.places, ", "))
	}
}

type group struct {
	text   string
	places []string
}

// WHY: one change touches several files of a kind, the two workflows of a
// pin: the owner reads what it is once, then where.
func grouped(items []Item) []group {
	out := make([]group, 0, len(items))
	at := map[string]int{}
	for _, it := range items {
		i, ok := at[it.Text]
		if !ok {
			i = len(out)
			at[it.Text] = i
			out = append(out, group{text: it.Text})
		}
		out[i].places = append(out[i].places, "`"+where(it)+"`")
	}
	return out
}

func where(it Item) string {
	switch {
	case it.File == "":
		return "the change"
	case it.Line > 0:
		return fmt.Sprintf("%s:%d", it.File, it.Line)
	}
	return it.File
}
