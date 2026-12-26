package launch_test

import (
	"strings"
	"testing"
)

// WHY: Windows calls neither a path from "\" nor Git Bash's "/c/"
// absolute: the launcher refuses both rather than join them to the cwd.
func TestAWindowsPathFromTheDrivesRootIsRefused(t *testing.T) {
	r := newRig(t).pulled()
	r.repo.Root = t.TempDir()
	for _, file := range []string{`\Users\u\repo\.github\x`, "/c/Users/u/repo/.github/x"} {
		got := r.run(t, writeTo(t, r.repo.Root, file), "hook", "pre-tool")
		if got.code != 2 || !strings.Contains(got.err, "from the drive's root") {
			t.Errorf("%s ended %d: %s", file, got.code, got.err)
		}
	}
}
