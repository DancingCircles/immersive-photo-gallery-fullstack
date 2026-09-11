package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/analysis"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/config"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/postgres"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/recommendation"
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
	var analyzer ingestion.CompletionAnalyzer
	var analysisWorkflow *analysis.Workflow
	var analysisRepository *postgres.AnalysisRepository
	if cfg.Enrichment.Enabled {
		deepseek, err := analysis.NewDeepSeekVisionClient(cfg.Enrichment.DeepSeekBaseURL, cfg.Enrichment.DeepSeekAPIKey, cfg.Enrichment.DeepSeekVisionModel, &http.Client{Timeout: cfg.Enrichment.DeepSeekTimeout})
		if err != nil {
			logger.Error("DeepSeek configuration failed", "error", err)
			os.Exit(1)
		}
		analysisRepository = postgres.NewAnalysisRepository(pool, cfg.Enrichment.DeepSeekVisionModel)
		analysisService, err := analysis.NewService(deepseek, analysisRepository)
		if err != nil {
			logger.Error("analysis service configuration failed", "error", err)
			os.Exit(1)
		}
		analysisWorkflow, err = analysis.NewWorkflow(objects, analysisService, analysisRepository)
		if err != nil {
			logger.Error("analysis workflow configuration failed", "error", err)
			os.Exit(1)
		}
		analyzer = analysisWorkflow
	}
	processor, err := ingestion.NewService(ingestion.ServiceConfig{TempDir: cfg.Ingestion.TempDir, RetryPolicy: policy, Analyzer: analyzer}, ingestion.NewHTTPDownloader(nil), ingestion.MediaInspector{}, deduplicator, mediaStore, repository)
	if err != nil {
		logger.Error("ingestion service configuration failed", "error", err)
		os.Exit(1)
	}
	runner := worker.NewRunner(repository, processor, cfg.WorkerConcurrency, logger)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if analysisWorkflow != nil {
		go retryAnalyses(ctx, analysisWorkflow, analysisRepository, logger)
	}
	go recommendation.Run(ctx, recommendation.NewService(postgres.NewRecommendationRepository(pool)), logger)

	if err := runner.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("worker stopped unexpectedly", "error", err)
		os.Exit(1)
	}
}

func retryAnalyses(ctx context.Context, workflow *analysis.Workflow, repository *postgres.AnalysisRepository, logger *slog.Logger) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		if err := workflow.RetryPending(ctx, repository, 8); err != nil && ctx.Err() == nil {
			logger.Error("retry pending analyses", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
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
