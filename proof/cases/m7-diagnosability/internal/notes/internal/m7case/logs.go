package m7case

import (
	"context"
	"log/slog"
)

var logger = slog.Default()

func Saved(ctx context.Context, log *slog.Logger, id string) {
	logger.InfoContext(ctx, "saved", slog.String("id", id))
	log.InfoContext(ctx, "saved "+id)
	log.InfoContext(ctx, "saved", "id", id, slog.Int("size", 1))
	log.InfoContext(ctx, "saved", slog.String("noteId", id))
	log.InfoContext(ctx, "saved", slog.String("time", id), slog.String("level", id), slog.String("msg", id), slog.String("source", id))
}
