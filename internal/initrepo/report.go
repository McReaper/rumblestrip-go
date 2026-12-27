package initrepo

import (
	"fmt"
	"strings"
)

// Lines is r as init prints it: a line for each file, by what became of
// it, then the files it left as they are.
func (r Report) Lines() string {
	var b strings.Builder
	for _, p := range r.Written {
		fmt.Fprintf(&b, "written: %s\n", p)
	}
	for _, p := range r.Same {
		fmt.Fprintf(&b, "already Rumblestrip's: %s\n", p)
	}
	for _, p := range r.Repinned {
		fmt.Fprintf(&b, "moved to Rumblestrip's pin, its only change: %s\n", p)
	}
	for _, p := range r.Updated {
		fmt.Fprintf(&b, "given what Rumblestrip needs in it, the rest kept: %s\n", p)
	}
	for _, p := range r.Kept {
		fmt.Fprintf(&b, "kept, it differs from Rumblestrip's: %s (delete it and run rumblestrip init again to take Rumblestrip's)\n", p)
	}
	for _, p := range r.Removed {
		fmt.Fprintf(&b, "removed, Rumblestrip no longer keeps it: %s\n", p)
	}
	if len(r.Held) > 0 {
		fmt.Fprintf(&b, "left as they are, and not written if missing: %s, as %s\n", strings.Join(r.Held, ", "), r.HeldBy)
	}
	return b.String()
}
