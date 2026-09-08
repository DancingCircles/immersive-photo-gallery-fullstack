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

	return Config{
		HTTPAddr:          valueOrDefault("HTTP_ADDR", defaultHTTPAddr),
		DatabaseURL:       databaseURL,
		ShutdownTimeout:   shutdownTimeout,
		WorkerConcurrency: workerConcurrency,
		LogLevel:          logLevel,
	}, nil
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
