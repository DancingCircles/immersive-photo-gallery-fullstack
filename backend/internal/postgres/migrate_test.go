package postgres_test

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestMigrate(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}

	ctx := context.Background()
	pool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(pool.Close)

	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatalf("first Migrate() error = %v", err)
	}
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatalf("second Migrate() error = %v", err)
	}

	for _, extension := range []string{"pg_trgm", "vector", "uuid-ossp"} {
		var exists bool
		if err := pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = $1)", extension).Scan(&exists); err != nil {
			t.Fatalf("query extension %q: %v", extension, err)
		}
		if !exists {
			t.Errorf("extension %q does not exist", extension)
		}
	}

	for _, table := range []string{"works", "work_assets", "work_attributions", "work_analyses", "recommendations", "recommendation_items"} {
		var exists bool
		if err := pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", "public."+table).Scan(&exists); err != nil {
			t.Fatalf("query table %q: %v", table, err)
		}
		if !exists {
			t.Errorf("table %q does not exist", table)
		}
	}
}

func TestMigrateSerializesConcurrentStartup(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open admin pool: %v", err)
	}
	defer admin.Close()

	databaseName := "migrate_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+databaseName); err != nil {
		t.Fatalf("create temporary database: %v", err)
	}
	defer func() {
		if _, err := admin.Exec(context.Background(), "DROP DATABASE "+databaseName); err != nil {
			t.Errorf("drop temporary database: %v", err)
		}
	}()

	temporaryURL := migrationDatabaseURL(t, databaseURL, databaseName)
	first, err := postgres.Open(ctx, temporaryURL)
	if err != nil {
		t.Fatalf("open first pool: %v", err)
	}
	defer first.Close()
	second, err := postgres.Open(ctx, temporaryURL)
	if err != nil {
		t.Fatalf("open second pool: %v", err)
	}
	defer second.Close()

	start := make(chan struct{})
	errors := make(chan error, 2)
	for _, pool := range []*pgxpool.Pool{first, second} {
		go func(pool *pgxpool.Pool) {
			<-start
			errors <- postgres.Migrate(ctx, pool)
		}(pool)
	}
	close(start)
	for range 2 {
		if err := <-errors; err != nil {
			t.Fatalf("concurrent migration: %v", err)
		}
	}
}

func migrationDatabaseURL(t *testing.T, databaseURL, databaseName string) string {
	t.Helper()
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatalf("parse TEST_DATABASE_URL: %v", err)
	}
	parsed.Path = "/" + databaseName
	return parsed.String()
}
