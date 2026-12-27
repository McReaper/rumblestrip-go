// Package plural writes a number of things in words a person reads.
package plural

import "fmt"

// Count is n of the thing one names: "1 problem", "2 problems". many is
// the plural when it isn't one with an s: "2 changes are".
func Count(n int, one string, many ...string) string {
	plural := one + "s"
	if len(many) > 0 {
		plural = many[0]
	}
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, plural)
}
