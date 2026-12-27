package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/doctor"
	"github.com/McReaper/rumblestrip-go/internal/initrepo"
	"github.com/McReaper/rumblestrip-go/internal/pin"
	"github.com/McReaper/rumblestrip-go/internal/platform/git"
	"github.com/McReaper/rumblestrip-go/internal/platform/plural"
	"github.com/McReaper/rumblestrip-go/internal/platform/registry"
	"github.com/spf13/cobra"
)

func doctorCommand(out io.Writer) *cobra.Command {
	return leaf("doctor", "As the owner, in the repository's clone: what stands between it and Rumblestrip working, changing nothing", func(cmd *cobra.Command) error {
		return runDoctor(cmd.Context(), out)
	})
}

// WHY: each gap in a repository's setup otherwise shows only once a pull
// request runs into it; doctor says them all at once, and what to run.
func runDoctor(ctx context.Context, out io.Writer) error {
	repo, err := git.OriginRepo(ctx, ".")
	if err != nil {
		return fmt.Errorf("rumblestrip doctor: run it in the repository's clone: %w", err)
	}
	top, err := git.Toplevel(ctx, ".")
	if err != nil {
		return fmt.Errorf("rumblestrip doctor: %w", err)
	}
	ghcr := registry.GHCR()
	lines := doctor.Run(ctx, doctor.Repository{Name: repo, Dir: top, API: initrepo.GH{}, Published: func(ctx context.Context, tag string) (bool, error) {
		return ghcr.Published(ctx, pin.ImageRepository, tag)
	}})
	var b strings.Builder
	failing := 0
	for _, l := range lines {
		mark := "ok  "
		if !l.OK {
			mark = "FAIL"
			failing++
		}
		fmt.Fprintf(&b, "%s %s\n", mark, l.Text)
	}
	if _, err := io.WriteString(out, b.String()); err != nil {
		return err
	}
	if failing > 0 {
		return fmt.Errorf("rumblestrip doctor: %s to fix", plural.Count(failing, "thing"))
	}
	_, err = io.WriteString(out, "rumblestrip doctor: Rumblestrip has all it needs here\n")
	return err
}
