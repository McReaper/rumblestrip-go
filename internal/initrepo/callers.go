package initrepo

import (
	"bytes"
	"os"
	"slices"

	"golang.org/x/mod/semver"
)

// WHY: init moves the callers only when every one the repository has
// differs from what it writes by nothing, or by an older release's pin
// alone; otherwise it says which one holds them, and why.
func callersHeld(root *os.Root, fs []File) string {
	for _, f := range fs {
		if !isCaller(f.Path) {
			continue
		}
		old, err := root.ReadFile(f.Path)
		if err != nil || bytes.Equal(old, f.Content) {
			continue
		}
		if why := pinHeld(f.Path, old, f.Content); why != "" {
			return why
		}
	}
	return ""
}

func isCaller(p string) bool {
	return slices.ContainsFunc(workflowFiles(), func(w file) bool { return w.path == p })
}

// WHY: a pin that names no release, a commit alone, can't be ordered.
// Nor can the release a pin's comment names be checked against its commit
// without the network: init takes the comment's word for it.
func pinHeld(p string, old, next []byte) string {
	was, is := pinTag(old), pinTag(next)
	switch {
	case !PinAlone(old, next):
		return p + " differs from what init writes beyond its pin, so it may hold your change: delete it, then run init again"
	case !semver.IsValid(was):
		return p + " pins a commit no release names, which init can't order: delete the callers, then run init again"
	case semver.Compare(was, is) >= 0:
		return p + " pins " + was + ", no older than this init's " + is + ": run the rumblestrip of that release or a later one"
	}
	return ""
}

// PinAlone reports whether two callers differ by their pins alone, if at
// all: Rumblestrip's commit, and the release its comment names.
func PinAlone(old, next []byte) bool {
	return bytes.Equal(anyPin.ReplaceAll(old, nil), anyPin.ReplaceAll(next, nil))
}

func pinTag(content []byte) string {
	m := anyPin.FindSubmatch(content)
	if m == nil {
		return ""
	}
	return string(m[1])
}
