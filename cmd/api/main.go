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

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/config"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/content"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/httpapi"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/postgres"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/search"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/storage"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("configuration error", "error", err)
		os.Exit(1)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: parseLogLevel(cfg.LogLevel)}))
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
	if cfg.Ingestion.MinIOEndpoint == "" {
		logger.Error("image storage configuration is required for the API")
		os.Exit(1)
	}
	objects, err := storage.NewMinIO(cfg.Ingestion.MinIOEndpoint, cfg.Ingestion.MinIOBucket, cfg.Ingestion.MinIOAccessKey, cfg.Ingestion.MinIOSecretKey, cfg.Ingestion.MinIOUseSSL)
	if err != nil {
		logger.Error("object storage configuration failed", "error", err)
		os.Exit(1)
	}
	var embedding search.EmbeddingProvider
	if cfg.Search.EmbeddingEnabled {
		provider, providerErr := search.NewHTTPMultimodalEmbeddingProvider(cfg.Search.EmbeddingBaseURL, cfg.Search.EmbeddingAPIKey, cfg.Search.EmbeddingModel, &http.Client{Timeout: cfg.Search.EmbeddingTimeout})
		if providerErr != nil {
			logger.Error("search embedding configuration failed", "error", providerErr)
			os.Exit(1)
		}
		embedding = provider
	}
	router := httpapi.NewRouterWithImages(content.NewService(postgres.NewContentRepositoryWithEmbedding(pool, embedding)), postgres.NewPublicImageStore(pool, objects), pool.Ping, logger)
	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		if shutdownErr := server.Shutdown(shutdownCtx); shutdownErr != nil {
			logger.Error("API shutdown failed", "error", shutdownErr)
		}
	}()

	logger.Info("API started", "address", cfg.HTTPAddr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("API stopped unexpectedly", "error", err)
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
