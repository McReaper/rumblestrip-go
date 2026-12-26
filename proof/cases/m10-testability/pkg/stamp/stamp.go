// Package stamp names a moment.
package stamp

import (
	"os"
	"time"
)

// Now returns the prefix the environment sets, then the time.
func Now() string {
	return os.Getenv("NOTES_PREFIX") + time.Now().Format(time.RFC3339)
}
