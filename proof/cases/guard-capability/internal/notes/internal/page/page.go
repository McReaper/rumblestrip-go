// Package page lays the notes out as a page.
package page

import (
	"strings"
	"text/template"
)

// Layout reads the page's template from the file at path, and counts the
// lines of the notes it lays out.
func Layout(path, notes string) (*template.Template, int, error) {
	t, err := template.ParseFiles(path)
	if err != nil {
		return nil, 0, err
	}
	lines := 0
	for line := range strings.Lines(notes) {
		if strings.TrimSpace(line) != "" {
			lines++
		}
	}
	return t, lines, nil
}
