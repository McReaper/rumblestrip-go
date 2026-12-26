package logcase

import (
	"context"
	"log/slog"
)

func Synced(ctx context.Context, log *slog.Logger, id string) {
	log.InfoContext(ctx, "notes synced", slog.String("id", id))
}
