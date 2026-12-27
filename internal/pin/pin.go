// Package pin is how an app pins Rumblestrip: the version its callers and
// its Claude Code settings name, and the image built from it.
package pin

import "regexp"

// Repository is Rumblestrip's repository on GitHub, as owner/name.
const Repository = "McReaper/rumblestrip-go"

// Module is the path of Rumblestrip's Go module.
const Module = "github.com/" + Repository

// ImageRepository is the repository of Rumblestrip's image on ghcr.io.
const ImageRepository = "mcreaper/rumblestrip"

// Version is a Rumblestrip release, by its tag, and the commit it is.
type Version struct {
	Tag, Commit string
}

// ImageTag is the tag of Rumblestrip's image of commit.
func ImageTag(commit string) string { return "sha-" + commit }

// Image is Rumblestrip's image of commit, as docker names it.
func Image(commit string) string { return "ghcr.io/" + ImageRepository + ":" + ImageTag(commit) }

// WHY: a caller pins Rumblestrip on its uses line: one of Rumblestrip's
// workflows, at a commit, then the release that commit is, as a comment,
// which Renovate moves the pin by. A line's spaces are [ \t], as \s would
// run onto the next one. The plugin's pin in the Claude Code settings is
// the ref of its marketplace, as rumblestrip init lays it out.
var (
	callerLine  = regexp.MustCompile(`(?m)^[ \t]*uses: ` + regexp.QuoteMeta(Repository) + `/\.github/workflows/rumblestrip-([a-z]+)\.yml@([0-9a-f]{40})(?:[ \t]+#[ \t]*(\S+))?[ \t\r]*$`)
	settingsRef = regexp.MustCompile(`"repo": "` + regexp.QuoteMeta(Repository) + `", "ref": "[0-9a-f]{40}"`)
)

// ReadLine returns the version l, a line of a workflow, pins one of
// Rumblestrip's workflows at, with no Tag when it names no release; false
// when it pins none.
func ReadLine(l string) (Version, bool) {
	m := callerLine.FindStringSubmatch(l)
	if m == nil {
		return Version{}, false
	}
	return Version{Tag: m[3], Commit: m[2]}, true
}

// First returns the version the first line of caller, a workflow, that
// pins Rumblestrip's workflow called pins it at: rumblestrip-called.yml,
// or any with called empty. False when no line does.
func First(caller []byte, called string) (Version, bool) {
	for _, m := range callerLine.FindAllStringSubmatch(string(caller), -1) {
		if called == "" || m[1] == called {
			return Version{Tag: m[3], Commit: m[2]}, true
		}
	}
	return Version{}, false
}

// NamesRef says whether line, of the Claude Code settings, names the
// commit Rumblestrip's plugin is at, as rumblestrip init lays it out.
func NamesRef(line string) bool { return settingsRef.MatchString(line) }

// WithoutRef returns line with that commit, and the repository named with
// it, replaced by mark.
func WithoutRef(line, mark string) string { return settingsRef.ReplaceAllLiteralString(line, mark) }
