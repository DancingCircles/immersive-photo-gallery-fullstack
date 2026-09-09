package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/config"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/postgres"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/storage"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/worker"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("configuration error", "error", err)
		os.Exit(1)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: parseLogLevel(cfg.LogLevel)}))
	if cfg.Ingestion.MinIOEndpoint == "" {
		logger.Error("ingestion configuration is required for the worker")
		os.Exit(1)
	}
	pool, err := postgres.Open(context.Background(), cfg.DatabaseURL)
	if err != nil {
		logger.Error("database connection failed", "error", err)
		os.Exit(1)
	}
	defer pool.Close()
	if err := postgres.Migrate(context.Background(), pool); err != nil {
		logger.Error("database migration failed", "error", err)
		os.Exit(1)
	}
	repository := postgres.NewIngestionRepository(pool)
	objects, err := storage.NewMinIO(cfg.Ingestion.MinIOEndpoint, cfg.Ingestion.MinIOBucket, cfg.Ingestion.MinIOAccessKey, cfg.Ingestion.MinIOSecretKey, cfg.Ingestion.MinIOUseSSL)
	if err != nil {
		logger.Error("object storage configuration failed", "error", err)
		os.Exit(1)
	}
	mediaStore, err := ingestion.NewMediaPipelineStore(objects)
	if err != nil {
		logger.Error("media pipeline configuration failed", "error", err)
		os.Exit(1)
	}
	deduplicator, err := ingestion.NewDatabaseDeduplicator(repository, ingestion.DefaultPerceptualDistance)
	if err != nil {
		logger.Error("duplicate checker configuration failed", "error", err)
		os.Exit(1)
	}
	policy, err := ingestion.NewRetryPolicy(cfg.Ingestion.MaxAttempts)
	if err != nil {
		logger.Error("retry policy configuration failed", "error", err)
		os.Exit(1)
	}
	processor, err := ingestion.NewService(ingestion.ServiceConfig{TempDir: cfg.Ingestion.TempDir, RetryPolicy: policy}, ingestion.NewHTTPDownloader(nil), ingestion.MediaInspector{}, deduplicator, mediaStore, repository)
	if err != nil {
		logger.Error("ingestion service configuration failed", "error", err)
		os.Exit(1)
	}
	runner := worker.NewRunner(repository, processor, cfg.WorkerConcurrency, logger)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := runner.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("worker stopped unexpectedly", "error", err)
		os.Exit(1)
	}
}

func parseLogLevel(level string) slog.Level {
	switch level {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
