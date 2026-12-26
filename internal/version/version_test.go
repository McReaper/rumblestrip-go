package version_test

import (
	"context"
	"errors"
	"runtime/debug"
	"testing"

	"github.com/McReaper/rumblestrip-go/internal/version"
)

const (
	commit = "b9d950c722b77d35120130ff707922197432e827"
	pseudo = "v0.10.1-0.20261226115546-b9d950c722b7"
)

// WHY: the image is built from a clone of main before a tag names the
// commit; go install records a release's tag, or a commit's
// pseudo-version. The tag the proxy gives is asked only for a build that
// isn't a release, and a proxy that fails leaves the commit, short.
func TestReleaseNamesTheTagElseTheShortCommit(t *testing.T) {
	down := errors.New("proxy.golang.org: dial tcp: i/o timeout")
	for _, c := range []struct {
		name     string
		version  string
		settings []debug.BuildSetting
		tag      string
		err      error
		asked    string
		want     string
	}{
		{"go install of a release", "v0.10.0", nil, "", nil, "", "v0.10.0"},
		{"go install of a pre-release", "v1.0.0-rc.1", nil, "", nil, "", "v1.0.0-rc.1"},
		{"the image, its commit tagged since", pseudo, cloned("false"), "v0.10.0", nil, commit, "v0.10.0"},
		{"the image, its commit tagged by none", pseudo, cloned("false"), pseudo, nil, commit, "b9d950c"},
		{"the image, the proxy down", pseudo, cloned("false"), "", down, commit, "b9d950c"},
		{"go install of a commit, the proxy down", pseudo, nil, "", down, "b9d950c722b7", "b9d950c"},
		{"a clone with changes", pseudo + "+dirty", cloned("true"), "v0.10.0", nil, "", "b9d950c+dirty"},
		{"a build that records no commit", "(devel)", nil, "v0.10.0", nil, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			var asked string
			tag := func(_ context.Context, commit string) (string, error) {
				asked = commit
				return c.tag, c.err
			}
			info := &debug.BuildInfo{Main: debug.Module{Path: "github.com/McReaper/rumblestrip-go", Version: c.version}, Settings: c.settings}
			if got := version.Release(t.Context(), info, tag); got != c.want || asked != c.asked {
				t.Errorf("Release = %q, asked the tag of %q; want %q, asked %q", got, asked, c.want, c.asked)
			}
		})
	}
}

// WHY: the review sheet's footer names the release without asking the
// proxy: a release by its tag, the image by its commit.
func TestOfflineNamesTheBinarysOwnTagElseItsShortCommit(t *testing.T) {
	for v, want := range map[string]string{"v0.10.0": "v0.10.0", pseudo: "b9d950c"} {
		info := &debug.BuildInfo{Main: debug.Module{Path: "github.com/McReaper/rumblestrip-go", Version: v}, Settings: cloned("false")}
		if got := version.Release(t.Context(), info, version.Offline); got != want {
			t.Errorf("Release of %s offline = %q, want %q", v, got, want)
		}
	}
}

func cloned(modified string) []debug.BuildSetting {
	return []debug.BuildSetting{{Key: "vcs", Value: "git"}, {Key: "vcs.revision", Value: commit}, {Key: "vcs.modified", Value: modified}}
}
