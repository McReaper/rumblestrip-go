// Package ghactions writes the workflow commands a step prints for GitHub
// Actions: an annotation on a file's line, or a notice on the run.
package ghactions

import "strings"

// Escape escapes a workflow command's message: GitHub reads one command a
// line, and a percent sign as the start of an escape.
func Escape(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(s)
}

// Command is a workflow command's line, like ::notice title=…::message:
// its name, its title, if any, and its message, each escaped, so no value
// ends it early or starts another.
func Command(name, title, message string) string {
	line := "::" + name
	if title != "" {
		line += " title=" + EscapeProperty(title)
	}
	return line + "::" + Escape(message) + "\n"
}

// EscapeProperty escapes the value of a workflow command's property, a
// file or a title: a colon ends the properties, and a comma ends one.
func EscapeProperty(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C").Replace(s)
}
