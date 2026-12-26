// Package version names the release of the Rumblestrip that runs, from what
// Go recorded when it built the binary.
package version

import (
	"context"
	"runtime/debug"
	"slices"

	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

// Tag gives the version that names a commit of Rumblestrip: its release
// tag, or a pseudo-version when no tag names it.
type Tag func(ctx context.Context, commit string) (string, error)

// Offline is a Tag that asks no one, for what mustn't wait on the network:
// a build that isn't a release then names its commit.
func Offline(context.Context, string) (string, error) {
	return "", nil
}

// Release names the release info describes: its tag, else its commit,
// short. The image is built before a tag names its commit, so a build
// that isn't a release asks tag. A tag that fails, or names no release,
// leaves the commit. A build with changes no commit holds is its commit,
// short, then +dirty. A build that records no commit names none.
func Release(ctx context.Context, info *debug.BuildInfo, tag Tag) string {
	if isRelease(info.Main.Version) {
		return info.Main.Version
	}
	commit := commitOf(info)
	switch {
	case commit == "":
		return ""
	case slices.Contains(info.Settings, debug.BuildSetting{Key: "vcs.modified", Value: "true"}):
		return short(commit) + "+dirty"
	}
	if v, err := tag(ctx, commit); err == nil && isRelease(v) {
		return v
	}
	return short(commit)
}

// WHY: a pseudo-version names a commit, not a release; a build's
// +dirty says the binary isn't any commit.
func isRelease(v string) bool {
	return semver.IsValid(v) && semver.Build(v) == "" && !module.IsPseudoVersion(v)
}

// WHY: a build from a clone records its commit; go install at a commit
// records only the pseudo-version that ends with it.
func commitOf(info *debug.BuildInfo) string {
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" {
			return s.Value
		}
	}
	if rev, err := module.PseudoVersionRev(info.Main.Version); err == nil {
		return rev
	}
	return ""
}

// WHY: seven characters name a commit as git and GitHub show it.
func short(commit string) string {
	return commit[:min(7, len(commit))]
}
