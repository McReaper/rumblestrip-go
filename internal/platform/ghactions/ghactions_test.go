package ghactions_test

import (
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/platform/ghactions"
)

// WHY: GitHub reads a workflow command a line: a message's line break, or
// a property's colon or comma, would end it early, and a percent sign
// would start an escape. A command escapes its title and its message.
func TestACommandsMessageAndPropertiesAreEscaped(t *testing.T) {
	for _, c := range []struct{ in, message, property string }{
		{"plain words", "plain words", "plain words"},
		{"100%\r\ndone", "100%25%0D%0Adone", "100%25%0D%0Adone"},
		{"ci.yml:3, a job", "ci.yml:3, a job", "ci.yml%3A3%2C a job"},
		{"x\n::error::forged", "x%0A::error::forged", "x%0A%3A%3Aerror%3A%3Aforged"},
	} {
		if got := ghactions.Escape(c.in); got != c.message {
			t.Errorf("Escape(%q) = %q, want %q", c.in, got, c.message)
		}
		if got := ghactions.EscapeProperty(c.in); got != c.property {
			t.Errorf("EscapeProperty(%q) = %q, want %q", c.in, got, c.property)
		}
		if got, want := ghactions.Command("error", c.in, c.in), "::error title="+c.property+"::"+c.message+"\n"; got != want {
			t.Errorf("Command(error, %q, %q) = %q, want %q", c.in, c.in, got, want)
		}
	}
	if got := ghactions.Command("notice", "", "a\nb"); got != "::notice::a%0Ab\n" {
		t.Errorf("a command with no title = %q", got)
	}
}
