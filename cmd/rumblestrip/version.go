package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime/debug"
	"time"

	"github.com/spf13/cobra"

	"github.com/McReaper/rumblestrip-go/internal/pin"
	"github.com/McReaper/rumblestrip-go/internal/platform/gomod"
	"github.com/McReaper/rumblestrip-go/internal/version"
)

// WHY: a proxy fetching a commit from GitHub for the first time takes
// seconds; one that takes longer than this leaves the commit.
const tagWait = 30 * time.Second

func versionCommand(out io.Writer) *cobra.Command {
	return leaf("version", "Print Rumblestrip's release: the tag of the commit it was built from, else that commit, short", func(cmd *cobra.Command) error {
		release := version.Release(cmd.Context(), ownBuild(), proxyTag(cmd.ErrOrStderr()))
		if _, err := fmt.Fprintln(out, release); err != nil {
			return fmt.Errorf("version: %w", err)
		}
		return nil
	})
}

// WHY: the review sheet's job names the release in the merge commit, and
// then posts the owner's approval. A module proxy that doesn't answer in
// time leaves the commit, and the log says why: the job never waits on it.
func proxyTag(stderr io.Writer) version.Tag {
	return func(ctx context.Context, commit string) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, tagWait)
		defer cancel()
		v, err := gomod.Version(ctx, pin.Module, commit)
		if errors.Is(err, context.DeadlineExceeded) {
			err = fmt.Errorf("the module proxy didn't answer in %s", tagWait)
		}
		if err != nil {
			_, werr := fmt.Fprintf(stderr, "rumblestrip: the release is the commit, as its tag couldn't be read: %v\n", err)
			return "", errors.Join(err, werr)
		}
		return v, nil
	}
}

// WHY: a binary built without module support records nothing, and names
// no release.
func ownBuild() *debug.BuildInfo {
	if info, ok := debug.ReadBuildInfo(); ok {
		return info
	}
	return &debug.BuildInfo{}
}
