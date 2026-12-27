package check

import (
	"context"

	"github.com/McReaper/rumblestrip-go/internal/staledocs"
)

func docsGate(ctx context.Context, o Options) Result {
	fs, err := staledocs.Check(ctx, o.Dir, o.Base)
	if err != nil {
		return failed(err)
	}
	return Result{Findings: unique(fs)}
}
