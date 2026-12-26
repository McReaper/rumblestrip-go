package op

import "fmt"

// Limit is how many items an operation that returns a list may return. An
// operation's Args hold one, optional, and read it with Within.
//
// WHY: every operation that returns a list takes a Limit (rumblestrip-vet
// boundedlist), and a bare integer named limit isn't one: the range check
// has one home, here, so no operation copies it or forgets it.
type Limit int

// Within returns the limit given, or def when none was, and an error naming
// the range when it is outside 1 to maxLimit.
func (l *Limit) Within(def, maxLimit int) (int, error) {
	limit := def
	if l != nil {
		limit = int(*l)
	}
	if limit < 1 || limit > maxLimit {
		return 0, fmt.Errorf("limit %d is out of range: give 1 to %d", limit, maxLimit)
	}
	return limit, nil
}
