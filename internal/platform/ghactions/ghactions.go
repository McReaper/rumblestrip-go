// Package ghactions writes what a step gives GitHub Actions: the workflow
// commands it prints, an annotation on a file's line or a notice on the
// run, its outputs, and its part of the run's summary.
package ghactions

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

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

// Output is one of a step's outputs: its name and its value.
type Output struct {
	Name  string
	Value any
}

// Outputs is values as a step writes them to stdout, which the step
// appends to $GITHUB_OUTPUT: a name=value line each.
//
// WHY: a value is JSON, which holds no line break of its own.
func Outputs(values ...Output) (string, error) {
	var b strings.Builder
	for _, v := range values {
		data, err := json.Marshal(v.Value)
		if err != nil {
			return "", fmt.Errorf("the output %s: %w", v.Name, err)
		}
		fmt.Fprintf(&b, "%s=%s\n", v.Name, data)
	}
	return b.String(), nil
}

// AppendSummary adds text to the run's summary, the file a step's
// $GITHUB_STEP_SUMMARY names.
func AppendSummary(file, text string) (err error) {
	root, err := os.OpenRoot(filepath.Dir(file))
	if err != nil {
		return fmt.Errorf("ci: the run's summary: %w", err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	f, err := root.OpenFile(filepath.Base(file), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("ci: the run's summary: %w", err)
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	if _, err := io.WriteString(f, text); err != nil {
		return fmt.Errorf("ci: the run's summary: %w", err)
	}
	return nil
}
