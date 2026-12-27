package main

import (
	"fmt"
	"io"

	"github.com/McReaper/rumblestrip-go/internal/hook"
	"github.com/spf13/cobra"
)

// WHY: the process exits with this code, not 1: Claude Code reads a
// hook's code 2 as "refuse the tool call, and show my stderr to Claude".
type exitCode int

func (c exitCode) Error() string { return fmt.Sprintf("exit %d", int(c)) }

func hookCommand() *cobra.Command {
	h := &cobra.Command{Use: "hook", Short: "Claude Code hooks: a gesture refused before it runs, feedback after each edit, the full check before a push"}
	h.AddCommand(&cobra.Command{
		Use:   "session-start",
		Short: "Tell the agent which docs its change must reread; quiet when none",
		Args:  cobra.NoArgs,
		RunE:  sessionStartHook,
	}, &cobra.Command{
		Use:   "post-edit",
		Short: "Lint the package of the Go file just edited; findings go back to the agent",
		Args:  cobra.NoArgs,
		RunE:  postEditHook,
	}, &cobra.Command{
		Use:   "pre-tool",
		Short: "Refuse a command or an edit that reaches past Rumblestrip (merging, pushing to the default branch, a force push, skipping hooks, editing CI or settings), and a push the check fails",
		Args:  cobra.NoArgs,
		RunE:  preToolHook,
	})
	return h
}

// WHY: a session starts whatever its input says: one that can't be read
// names no directory.
func sessionStartHook(cmd *cobra.Command, _ []string) error {
	in, err := hook.ReadInput(cmd.InOrStdin())
	if err != nil {
		in.Cwd = ""
	}
	if _, err := io.WriteString(cmd.OutOrStdout(), hook.SessionStart(cmd.Context(), in)); err != nil {
		return fmt.Errorf("write the docs to reread: %w", err)
	}
	return nil
}

func postEditHook(cmd *cobra.Command, _ []string) error {
	in, err := hook.ReadInput(cmd.InOrStdin())
	if err != nil {
		return err
	}
	said, err := hook.PostEdit(cmd.Context(), in)
	if err != nil {
		return err
	}
	return tell(cmd, said)
}

func preToolHook(cmd *cobra.Command, _ []string) error {
	in, err := hook.ReadInput(cmd.InOrStdin())
	if err != nil {
		return err
	}
	return tell(cmd, hook.PreTool(cmd.Context(), in, checkDefaults()))
}

// WHY: Claude Code refuses the tool call on exit code 2 and shows the
// agent what the hook wrote to stderr; a hook with nothing to say exits 0.
func tell(cmd *cobra.Command, said string) error {
	if said == "" {
		return nil
	}
	if _, err := io.WriteString(cmd.ErrOrStderr(), said); err != nil {
		return fmt.Errorf("write the hook's feedback: %w", err)
	}
	return exitCode(2)
}
