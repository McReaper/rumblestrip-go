package list

import (
	"context"
	"os/exec"
)

// Reveal opens the notes' folder in the Explorer, which only Windows has.
func Reveal(ctx context.Context, dir string) error {
	return exec.CommandContext(ctx, "explorer.exe", dir).Run()
}
