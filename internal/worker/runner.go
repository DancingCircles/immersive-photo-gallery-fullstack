// Package worker hosts asynchronous pipeline processing.
package worker

import (
	"context"
	"log/slog"
)

// Run owns the worker lifecycle. Job consumers are added with the ingestion pipeline.
func Run(ctx context.Context, logger *slog.Logger) error {
	logger.Info("worker started")
	<-ctx.Done()
	logger.Info("worker stopped", "reason", ctx.Err())
	return ctx.Err()
}
