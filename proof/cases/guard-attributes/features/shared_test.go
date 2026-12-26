package features_test

import "strings"

// WHY: a scenario names a note by its title, which the program trims.
func trimmed(title string) string {
	return strings.TrimSpace(title)
}
