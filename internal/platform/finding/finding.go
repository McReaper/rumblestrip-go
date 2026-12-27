// Package finding is what every gate of Rumblestrip finds, in one type,
// written out only where it is read: the log, JSON, GitHub's annotations
// and summary, and the review sheet.
package finding

import (
	"slices"
	"strconv"
	"strings"
)

// NoLine is the Line of a finding that names no line: a package's, whose
// directory is its File, or one that names no place at all.
const NoLine = -1

// Finding is one thing a gate found. Rule names what it breaks, for the
// agent to look up, and Criterion the criterion of the spec it proves.
// File is from the module's root, with slashes, at Line, 0 for the whole
// file, and Column when a tool names one. Subject is what the finding is
// about, in the owner's words, and Fix what the agent does about it.
type Finding struct {
	Rule      string
	Criterion string
	File      string
	Line      int
	Column    int
	Subject   string
	Fix       string
}

// Message is the finding's sentence, the criterion first: each of its
// criterion, subject and fix it has, as in "T2: subject: fix".
func (f Finding) Message() string {
	return join(f.Criterion, f.Subject, f.Fix)
}

// String is the finding's line in the log, "file:line: rule: message",
// with what it has of each.
func (f Finding) String() string {
	return f.place() + join(f.Rule, f.Message())
}

func (f Finding) place() string {
	switch {
	case f.Line == NoLine && f.File == "":
		return ""
	case f.Line == NoLine:
		return f.File + ": "
	case f.Column > 0:
		return f.File + ":" + strconv.Itoa(f.Line) + ":" + strconv.Itoa(f.Column) + ": "
	}
	return f.File + ":" + strconv.Itoa(f.Line) + ": "
}

func join(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), ": ")
}
