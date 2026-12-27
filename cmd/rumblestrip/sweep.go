package main

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/sweep"
	"github.com/spf13/cobra"
)

func sweepCommand(out io.Writer) *cobra.Command {
	var asJSON bool
	cmd := leaf("sweep", "Check the whole module: code only tests reach, over-exported names, duplicate log messages, domain rules copied outside the domain", func(_ *cobra.Command) error { return runSweep(out, asJSON) })
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the findings as JSON")
	return cmd
}

func runSweep(out io.Writer, asJSON bool) error {
	dir, err := filepath.Abs(".")
	if err != nil {
		return fmt.Errorf("sweep: %w", err)
	}
	findings, err := sweep.Check(dir, guard.Systems())
	if err != nil {
		return fmt.Errorf("sweep: %w", err)
	}
	if asJSON {
		err = writeJSON(out, findings, nil)
	} else {
		err = writeSweepText(out, findings)
	}
	if err != nil {
		return err
	}
	if len(findings) > 0 {
		return errFindings
	}
	return nil
}

func writeSweepText(out io.Writer, findings []sweep.Finding) error {
	var b strings.Builder
	for _, f := range findings {
		fmt.Fprintf(&b, "%s\n", f)
	}
	if _, err := io.WriteString(out, b.String()); err != nil {
		return fmt.Errorf("print findings: %w", err)
	}
	return nil
}
