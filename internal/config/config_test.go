package config

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestLoadRequiresDatabaseURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "")

	_, err := Load()

	if err == nil || err.Error() != "config: DATABASE_URL is required" {
		t.Fatalf("Load() error = %v, want required database URL error", err)
	}
}

func TestLoadRejectsNonPositiveWorkerConcurrency(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("WORKER_CONCURRENCY", "0")

	_, err := Load()

	if err == nil || !strings.Contains(err.Error(), "WORKER_CONCURRENCY must be greater than zero") {
		t.Fatalf("Load() error = %v, want worker concurrency validation error", err)
	}
}

func TestLoadAppliesDefaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("HTTP_ADDR", "")
	t.Setenv("SHUTDOWN_TIMEOUT", "")
	t.Setenv("WORKER_CONCURRENCY", "")
	t.Setenv("LOG_LEVEL", "")

	got, err := Load()

	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got.HTTPAddr != ":8080" {
		t.Errorf("HTTPAddr = %q, want %q", got.HTTPAddr, ":8080")
	}
	if got.ShutdownTimeout != 10*time.Second {
		t.Errorf("ShutdownTimeout = %s, want %s", got.ShutdownTimeout, 10*time.Second)
	}
	if got.WorkerConcurrency != 1 {
		t.Errorf("WorkerConcurrency = %d, want 1", got.WorkerConcurrency)
	}
	if got.LogLevel != "info" {
		t.Errorf("LogLevel = %q, want %q", got.LogLevel, "info")
	}
}

func TestLoadIngestionRejectsBlankBucket(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("MINIO_ENDPOINT", "minio:9000")
	t.Setenv("MINIO_BUCKET", "")

	_, err := Load()

	if err == nil || !strings.Contains(err.Error(), "MINIO_BUCKET is required") {
		t.Fatalf("Load() error = %v, want missing bucket error", err)
	}
}

func TestLoadIngestionDefaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("MINIO_ENDPOINT", "")
	t.Setenv("MINIO_BUCKET", "")
	t.Setenv("INGESTION_MAX_ATTEMPTS", "")
	t.Setenv("INGESTION_TEMP_DIR", "")

	got, err := Load()

	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got.Ingestion.MaxAttempts != 3 {
		t.Errorf("MaxAttempts = %d, want 3", got.Ingestion.MaxAttempts)
	}
	if got.Ingestion.TempDir != os.TempDir() {
		t.Errorf("TempDir = %q, want process temporary directory %q", got.Ingestion.TempDir, os.TempDir())
	}
}

func TestLoadIngestionRejectsMoreThanTwoRetries(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("INGESTION_MAX_ATTEMPTS", "4")

	_, err := Load()

	if err == nil || !strings.Contains(err.Error(), "INGESTION_MAX_ATTEMPTS must be between 1 and 3") {
		t.Fatalf("Load() error = %v, want maximum-attempt validation error", err)
	}
}

func TestLoadEnrichmentRequiresDeepSeekSettingsOnlyWhenEnabled(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("ENRICHMENT_ENABLED", "true")
	t.Setenv("DEEPSEEK_BASE_URL", "")
	t.Setenv("DEEPSEEK_API_KEY", "")
	t.Setenv("DEEPSEEK_VISION_MODEL", "")

	_, err := Load()

	if err == nil || !strings.Contains(err.Error(), "DEEPSEEK_BASE_URL") {
		t.Fatalf("Load() error = %v, want enabled DeepSeek settings error", err)
	}
}

func TestLoadEnrichmentDefaultsToDisabledWithoutCredentials(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("ENRICHMENT_ENABLED", "")
	t.Setenv("DEEPSEEK_BASE_URL", "")
	t.Setenv("DEEPSEEK_API_KEY", "")
	t.Setenv("DEEPSEEK_VISION_MODEL", "")
	t.Setenv("DEEPSEEK_TIMEOUT", "")

	got, err := Load()

	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got.Enrichment.Enabled || got.Enrichment.DeepSeekTimeout != 30*time.Second {
		t.Fatalf("Enrichment = %+v, want disabled with 30s timeout", got.Enrichment)
	}
}

func TestLoadDailyCollectorRequiresContactableUserAgent(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://example")
	t.Setenv("DAILY_INGEST_ENABLED", "true")
	t.Setenv("WIKIMEDIA_USER_AGENT", "")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "WIKIMEDIA_USER_AGENT") {
		t.Fatalf("Load error = %v", err)
	}
	t.Setenv("WIKIMEDIA_USER_AGENT", "gallery/1.0 (contact@example.com)")
	config, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !config.Daily.Enabled || config.Daily.TargetCount != 20 || config.Daily.CandidateLimit != 120 {
		t.Fatalf("daily = %+v", config.Daily)
	}
}
