package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/analysis"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/config"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/daily"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/enrichment"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/postgres"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/recommendation"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/search"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/source"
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
	var analysisWorkflow *analysis.Workflow
	var analysisRepository *postgres.AnalysisRepository
	var deepseek *analysis.DeepSeekVisionClient
	var exhibitionGate ingestion.ExhibitionGate
	var admissionScoreState ingestion.AdmissionScoreState
	var embedding search.EmbeddingProvider
	if cfg.Search.EmbeddingEnabled {
		provider, providerErr := search.NewHTTPMultimodalEmbeddingProvider(cfg.Search.EmbeddingBaseURL, cfg.Search.EmbeddingAPIKey, cfg.Search.EmbeddingModel, &http.Client{Timeout: cfg.Search.EmbeddingTimeout})
		if providerErr != nil {
			logger.Error("search embedding configuration failed", "error", providerErr)
			os.Exit(1)
		}
		embedding = provider
		analysisRepository = postgres.NewAnalysisRepositoryWithEmbeddingAndMedia(pool, "search-index", embedding, objects)
	}
	if cfg.Enrichment.Enabled {
		deepseek, err = analysis.NewDeepSeekVisionClient(cfg.Enrichment.DeepSeekBaseURL, cfg.Enrichment.DeepSeekAPIKey, cfg.Enrichment.DeepSeekVisionModel, &http.Client{Timeout: cfg.Enrichment.DeepSeekTimeout})
		if err != nil {
			logger.Error("DeepSeek configuration failed", "error", err)
			os.Exit(1)
		}
		analysisRepository = postgres.NewAnalysisRepositoryWithEmbeddingAndMedia(pool, cfg.Enrichment.DeepSeekVisionModel, embedding, objects)
		analysisService, err := analysis.NewService(deepseek, analysisRepository)
		if err != nil {
			logger.Error("analysis service configuration failed", "error", err)
			os.Exit(1)
		}
		analysisWorkflow, err = analysis.NewWorkflow(objects, analysisService)
		if err != nil {
			logger.Error("analysis workflow configuration failed", "error", err)
			os.Exit(1)
		}
		exhibitionGate, err = analysis.NewAdmissionCurator(deepseek, analysisRepository)
		if err != nil {
			logger.Error("admission curation configuration failed", "error", err)
			os.Exit(1)
		}
		admissionScoreState = postgres.NewEnrichmentRepository(pool)
	}
	downloadUserAgent := cfg.Daily.WikimediaUserAgent
	processor, err := ingestion.NewService(ingestion.ServiceConfig{
		TempDir:             cfg.Ingestion.TempDir,
		RetryPolicy:         policy,
		Gate:                exhibitionGate,
		AdmissionScoreState: admissionScoreState,
	}, ingestion.NewHTTPDownloaderWithUserAgent(nil, downloadUserAgent), ingestion.MediaInspector{}, deduplicator, mediaStore, repository)
	if err != nil {
		logger.Error("ingestion service configuration failed", "error", err)
		os.Exit(1)
	}
	runner := worker.NewRunner(repository, processor, cfg.WorkerConcurrency, logger)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if analysisRepository != nil && embedding != nil {
		go func() {
			if err := analysisRepository.RebuildSearchDocuments(ctx); err != nil && ctx.Err() == nil {
				logger.Error("rebuild search embeddings", "error", err)
			}
		}()
	}
	if analysisWorkflow != nil {
		enrichmentRepository := postgres.NewEnrichmentRepository(pool)
		go enrichment.Run(ctx, enrichmentRepository, fmt.Sprintf("worker-%d", os.Getpid()), logger,
			func(ctx context.Context, job enrichment.Job) error {
				return analysisWorkflow.AnalyzeStored(ctx, job.WorkID, job.ObjectKey, job.ContentType)
			},
			func(ctx context.Context, job enrichment.Job) error {
				title, description, rubric, err := analysisRepository.InterpretationInput(ctx, job.WorkID)
				if err != nil {
					return err
				}
				image, err := analysisWorkflow.LoadStored(ctx, job.ObjectKey, job.ContentType)
				if err != nil {
					return err
				}
				interpretation, err := analysis.WriteInterpretation(ctx, deepseek, image, title, description, rubric)
				if err != nil {
					return err
				}
				return analysisRepository.SaveInterpretation(ctx, job.WorkID, interpretation)
			},
		)
	}
	recommendationService := recommendation.NewService(postgres.NewRecommendationRepository(pool))
	if cfg.Daily.Enabled {
		adapter, err := source.NewWikimediaAdapterWithUserAgent("", cfg.Daily.WikimediaUserAgent, nil)
		if err != nil {
			logger.Error("Wikimedia configuration failed", "error", err)
			os.Exit(1)
		}
		curator, err := daily.NewCurator(adapter, postgres.NewDailyRepository(pool), repository, cfg.Daily.TargetCount, cfg.Daily.CandidateLimit)
		if err != nil {
			logger.Error("daily curator configuration failed", "error", err)
			os.Exit(1)
		}
		go daily.Run(ctx, curator, logger, func(ctx context.Context, completedAt time.Time) error {
			return recommendationService.Generate(ctx, completedAt)
		})
	}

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
