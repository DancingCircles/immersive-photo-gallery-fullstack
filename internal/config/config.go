// Package config loads process configuration from the environment.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultHTTPAddr          = ":8080"
	defaultShutdownTimeout   = 10 * time.Second
	defaultWorkerConcurrency = 1
	defaultLogLevel          = "info"
)

// Config contains the environment-dependent process settings.
type Config struct {
	HTTPAddr          string
	DatabaseURL       string
	ShutdownTimeout   time.Duration
	WorkerConcurrency int
	LogLevel          string
	Ingestion         IngestionConfig
	Enrichment        EnrichmentConfig
	Search            SearchConfig
	Daily             DailyConfig
}

// EnrichmentConfig contains the opt-in visual-provider settings used by the worker.
type EnrichmentConfig struct {
	Enabled             bool
	DeepSeekBaseURL     string
	DeepSeekAPIKey      string
	DeepSeekVisionModel string
	DeepSeekTimeout     time.Duration
}

// SearchConfig controls the optional multimodal embedding provider.
// Lexical search remains enabled when embeddings are not configured.
type SearchConfig struct {
	EmbeddingEnabled bool
	EmbeddingBaseURL string
	EmbeddingAPIKey  string
	EmbeddingModel   string
	EmbeddingTimeout time.Duration
}

// IngestionConfig contains the object-storage settings used only by the worker.
type IngestionConfig struct {
	TempDir        string
	MinIOEndpoint  string
	MinIOBucket    string
	MinIOAccessKey string
	MinIOSecretKey string
	MinIOUseSSL    bool
	MaxAttempts    int
}

// DailyConfig controls the built-in Wikimedia-only daily curator.
type DailyConfig struct {
	Enabled                     bool
	WikimediaUserAgent          string
	TargetCount, CandidateLimit int
}

// Load parses configuration without retaining global mutable state.
func Load() (Config, error) {
	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if databaseURL == "" {
		return Config{}, fmt.Errorf("config: DATABASE_URL is required")
	}

	shutdownTimeout, err := duration("SHUTDOWN_TIMEOUT", defaultShutdownTimeout)
	if err != nil {
		return Config{}, err
	}
	workerConcurrency, err := positiveInt("WORKER_CONCURRENCY", defaultWorkerConcurrency)
	if err != nil {
		return Config{}, err
	}

	logLevel := strings.ToLower(valueOrDefault("LOG_LEVEL", defaultLogLevel))
	if !validLogLevel(logLevel) {
		return Config{}, fmt.Errorf("config: LOG_LEVEL must be debug, info, warn, or error")
	}
	ingestion, err := loadIngestion()
	if err != nil {
		return Config{}, err
	}
	enrichment, err := loadEnrichment()
	if err != nil {
		return Config{}, err
	}
	daily, err := loadDaily()
	if err != nil {
		return Config{}, err
	}
	search, err := loadSearch()
	if err != nil {
		return Config{}, err
	}

	return Config{
		HTTPAddr:          valueOrDefault("HTTP_ADDR", defaultHTTPAddr),
		DatabaseURL:       databaseURL,
		ShutdownTimeout:   shutdownTimeout,
		WorkerConcurrency: workerConcurrency,
		LogLevel:          logLevel,
		Ingestion:         ingestion,
		Enrichment:        enrichment,
		Search:            search,
		Daily:             daily,
	}, nil
}

func loadSearch() (SearchConfig, error) {
	enabled, err := strconv.ParseBool(valueOrDefault("SEARCH_EMBEDDING_ENABLED", "false"))
	if err != nil {
		return SearchConfig{}, fmt.Errorf("config: SEARCH_EMBEDDING_ENABLED must be true or false")
	}
	timeout, err := duration("SEARCH_EMBEDDING_TIMEOUT", 5*time.Second)
	if err != nil {
		return SearchConfig{}, err
	}
	config := SearchConfig{
		EmbeddingEnabled: enabled,
		EmbeddingBaseURL: strings.TrimSpace(os.Getenv("SEARCH_EMBEDDING_BASE_URL")),
		EmbeddingAPIKey:  strings.TrimSpace(os.Getenv("SEARCH_EMBEDDING_API_KEY")),
		EmbeddingModel:   strings.TrimSpace(os.Getenv("SEARCH_EMBEDDING_MODEL")),
		EmbeddingTimeout: timeout,
	}
	if config.EmbeddingEnabled && (config.EmbeddingBaseURL == "" || config.EmbeddingModel == "") {
		return SearchConfig{}, fmt.Errorf("config: SEARCH_EMBEDDING_BASE_URL and SEARCH_EMBEDDING_MODEL are required when SEARCH_EMBEDDING_ENABLED is true")
	}
	return config, nil
}

func loadDaily() (DailyConfig, error) {
	enabled, err := strconv.ParseBool(valueOrDefault("DAILY_INGEST_ENABLED", "false"))
	if err != nil {
		return DailyConfig{}, fmt.Errorf("config: DAILY_INGEST_ENABLED must be true or false")
	}
	target, err := boundedInt("DAILY_INGEST_TARGET", 20, 1, 100)
	if err != nil {
		return DailyConfig{}, err
	}
	limit, err := boundedInt("DAILY_INGEST_CANDIDATE_LIMIT", 120, target, 500)
	if err != nil {
		return DailyConfig{}, err
	}
	userAgent := strings.TrimSpace(os.Getenv("WIKIMEDIA_USER_AGENT"))
	if enabled && (userAgent == "" || (!strings.Contains(userAgent, "@") && !strings.Contains(userAgent, "http"))) {
		return DailyConfig{}, fmt.Errorf("config: WIKIMEDIA_USER_AGENT must include contact information when DAILY_INGEST_ENABLED is true")
	}
	return DailyConfig{Enabled: enabled, WikimediaUserAgent: userAgent, TargetCount: target, CandidateLimit: limit}, nil
}

func loadEnrichment() (EnrichmentConfig, error) {
	enabled, err := strconv.ParseBool(valueOrDefault("ENRICHMENT_ENABLED", "false"))
	if err != nil {
		return EnrichmentConfig{}, fmt.Errorf("config: ENRICHMENT_ENABLED must be true or false")
	}
	timeout, err := duration("DEEPSEEK_TIMEOUT", 30*time.Second)
	if err != nil {
		return EnrichmentConfig{}, err
	}
	config := EnrichmentConfig{
		Enabled:             enabled,
		DeepSeekBaseURL:     strings.TrimSpace(os.Getenv("DEEPSEEK_BASE_URL")),
		DeepSeekAPIKey:      strings.TrimSpace(os.Getenv("DEEPSEEK_API_KEY")),
		DeepSeekVisionModel: strings.TrimSpace(os.Getenv("DEEPSEEK_VISION_MODEL")),
		DeepSeekTimeout:     timeout,
	}
	if config.Enabled && (config.DeepSeekBaseURL == "" || config.DeepSeekAPIKey == "" || config.DeepSeekVisionModel == "") {
		return EnrichmentConfig{}, fmt.Errorf("config: DEEPSEEK_BASE_URL, DEEPSEEK_API_KEY, and DEEPSEEK_VISION_MODEL are required when ENRICHMENT_ENABLED is true")
	}
	return config, nil
}

func loadIngestion() (IngestionConfig, error) {
	endpoint := strings.TrimSpace(os.Getenv("MINIO_ENDPOINT"))
	bucket := strings.TrimSpace(os.Getenv("MINIO_BUCKET"))
	if endpoint == "" && bucket != "" {
		return IngestionConfig{}, fmt.Errorf("config: MINIO_ENDPOINT is required when MINIO_BUCKET is set")
	}
	if endpoint != "" && bucket == "" {
		return IngestionConfig{}, fmt.Errorf("config: MINIO_BUCKET is required when MINIO_ENDPOINT is set")
	}
	maxAttempts, err := boundedInt("INGESTION_MAX_ATTEMPTS", 3, 1, 3)
	if err != nil {
		return IngestionConfig{}, err
	}
	useSSL, err := strconv.ParseBool(valueOrDefault("MINIO_USE_SSL", "false"))
	if err != nil {
		return IngestionConfig{}, fmt.Errorf("config: MINIO_USE_SSL must be true or false")
	}
	return IngestionConfig{TempDir: valueOrDefault("INGESTION_TEMP_DIR", os.TempDir()), MinIOEndpoint: endpoint, MinIOBucket: bucket, MinIOAccessKey: strings.TrimSpace(os.Getenv("MINIO_ACCESS_KEY")), MinIOSecretKey: strings.TrimSpace(os.Getenv("MINIO_SECRET_KEY")), MinIOUseSSL: useSSL, MaxAttempts: maxAttempts}, nil
}

func boundedInt(name string, fallback, minimum, maximum int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback, nil
	}

	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < minimum || parsed > maximum {
		return 0, fmt.Errorf("config: %s must be between %d and %d", name, minimum, maximum)
	}
	return parsed, nil
}

func duration(name string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback, nil
	}

	parsed, err := time.ParseDuration(raw)
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("config: %s must be a positive duration", name)
	}
	return parsed, nil
}

func positiveInt(name string, fallback int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback, nil
	}

	parsed, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("config: %s must be an integer", name)
	}
	if parsed <= 0 {
		return 0, fmt.Errorf("config: %s must be greater than zero", name)
	}
	return parsed, nil
}

func valueOrDefault(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func validLogLevel(level string) bool {
	switch level {
	case "debug", "info", "warn", "error":
		return true
	default:
		return false
	}
}
