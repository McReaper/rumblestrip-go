package list

import (
	"fmt"
	"strings"
)

// Lines splits a body into its non-blank lines, at most n of them.
func Lines(body string, n int) ([]string, error) {
	if n <= 0 {
		return nil, fmt.Errorf("at most %d lines: it must be positive", n)
	}
	var out []string
	for line := range strings.Lines(body) {
		if t := strings.TrimSpace(line); t != "" {
			out = append(out, t)
		}
		if len(out) == n {
			break
		}
	}
	return out, nil
}
