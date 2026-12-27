package check

import (
	"fmt"
	"strings"
)

// Lines is r as the log prints it: the gate's verdict, then each finding,
// each change for the owner to approve and each remark, a line each.
func (r Result) Lines() string {
	var b strings.Builder
	switch {
	case r.Off != "":
		fmt.Fprintf(&b, "off  %s: turned off by the owner: %s\n", r.Gate, r.Off)
	case r.Err != nil:
		fmt.Fprintf(&b, "FAIL %s: could not run: %v\n", r.Gate, r.Err)
	case len(r.Findings) > 0:
		fmt.Fprintf(&b, "FAIL %s\n", r.Gate)
	default:
		fmt.Fprintf(&b, "ok   %s\n", r.Gate)
	}
	for _, f := range r.Findings {
		fmt.Fprintf(&b, "  %s\n", f)
	}
	for _, n := range r.Notes {
		fmt.Fprintf(&b, "  for the owner to approve before merge: %s\n", n)
	}
	for _, n := range r.Remarks {
		fmt.Fprintf(&b, "  note: %s\n", n)
	}
	return b.String()
}

// Log is the check's log: each gate's Lines, then whether every gate
// passes. It returns too the names of the gates that fail.
func Log(results []Result) (log string, failing []string) {
	var b strings.Builder
	for _, r := range results {
		b.WriteString(r.Lines())
		if r.Failed() {
			failing = append(failing, r.Gate)
		}
	}
	switch {
	case len(failing) == 0:
		b.WriteString("rumblestrip check: every gate passes\n")
	case len(failing) == 1:
		fmt.Fprintf(&b, "rumblestrip check: 1 gate fails: %s\n", failing[0])
	default:
		fmt.Fprintf(&b, "rumblestrip check: %d gates fail: %s\n", len(failing), strings.Join(failing, ", "))
	}
	return b.String(), failing
}
