package domain

import (
	"maps"
	"slices"
	"strings"
)

// OneLine makes a title one line.
func OneLine(title string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(title)
}

// Lines counts the body's lines that hold words.
func Lines(body string) int {
	n := 0
	for line := range strings.Lines(body) {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n
}

// Tags returns the tags, sorted, and the one used most.
func Tags(counts map[string]int) ([]string, string) {
	most := ""
	for tag := range maps.Keys(counts) {
		if counts[tag] > counts[most] {
			most = tag
		}
	}
	return slices.Sorted(maps.Keys(counts)), most
}
