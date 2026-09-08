package postgres_test

import (
	"context"
	"os"
	"testing"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/postgres"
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
