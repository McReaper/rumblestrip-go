package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime/debug"
	"time"

	"github.com/spf13/cobra"

	"github.com/McReaper/rumblestrip-go/internal/platform/gomod"
	"github.com/McReaper/rumblestrip-go/internal/version"
)

func versionCommand(out io.Writer) *cobra.Command {
	return leaf("version", "Print Rumblestrip's release: the tag of the commit it was built from, else that commit, short", func(cmd *cobra.Command) error {
		return runVersion(cmd, out)
	})
}

// WHY: the review sheet's job names the release in the merge commit, and
// then posts the owner's approval. A module proxy that doesn't answer in
// time leaves the commit, and the log says why: the job never waits on it.
func runVersion(cmd *cobra.Command, out io.Writer) error {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		info = &debug.BuildInfo{}
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
	defer cancel()
	release := version.Release(ctx, info, func(ctx context.Context, commit string) (string, error) {
		v, err := gomod.Version(ctx, rumblestripModule, commit)
		if err != nil {
			_, werr := fmt.Fprintf(cmd.ErrOrStderr(), "rumblestrip: the release is the commit, as its tag couldn't be read: %v\n", err)
			return "", errors.Join(err, werr)
		}
		return v, nil
	})
	if _, err := fmt.Fprintln(out, release); err != nil {
		return fmt.Errorf("version: %w", err)
	}
	return nil
}
