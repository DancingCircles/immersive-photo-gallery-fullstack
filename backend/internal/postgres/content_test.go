package postgres_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/content"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/postgres"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestContentRepositoryListsWorksWithOpaqueCursor(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}

	ctx := context.Background()
	pool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	resetContentTables(t, ctx, pool)
	seedWork(t, ctx, pool, "newest", "published", time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC))
	seedWork(t, ctx, pool, "older", "published", time.Date(2026, 9, 7, 12, 0, 0, 0, time.UTC))
	seedWork(t, ctx, pool, "retired", "retired", time.Date(2026, 9, 6, 12, 0, 0, 0, time.UTC))

	repository := postgres.NewContentRepository(pool)
	first, err := repository.ListWorks(ctx, content.WorkFilters{Limit: 1})
	if err != nil {
		t.Fatalf("ListWorks() error = %v", err)
	}
	if len(first.Items) != 1 || first.Items[0].ID != "newest" || first.NextCursor == "" {
		t.Fatalf("first page = %+v, want newest work and cursor", first)
	}

	second, err := repository.ListWorks(ctx, content.WorkFilters{Limit: 1, Cursor: first.NextCursor})
	if err != nil {
		t.Fatalf("second ListWorks() error = %v", err)
	}
	if len(second.Items) != 1 || second.Items[0].ID != "older" {
		t.Fatalf("second page = %+v, want older work", second)
	}
}

func resetContentTables(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	_, err := pool.Exec(ctx, "TRUNCATE recommendation_items, recommendations, work_tags, tags, work_analyses, work_attributions, work_assets, works CASCADE")
	if err != nil {
		t.Fatalf("reset content tables: %v", err)
	}
}

func seedWork(t *testing.T, ctx context.Context, pool *pgxpool.Pool, id, status string, publishedAt time.Time) {
	t.Helper()
	_, err := pool.Exec(ctx, `INSERT INTO works (public_id, status, title, photographer_name, published_at)
		VALUES ($1, $2, $1, 'Photographer', $3)`, id, status, publishedAt)
	if err != nil {
		t.Fatalf("seed work %q: %v", id, err)
	}
	for _, kind := range []string{"display", "thumbnail"} {
		_, err = pool.Exec(ctx, `INSERT INTO work_assets (work_id, kind, url, width, height, format)
			SELECT id, $2, 'https://example.com/' || public_id || '.webp', 1200, 800, 'webp' FROM works WHERE public_id = $1`, id, kind)
		if err != nil {
			t.Fatalf("seed %s asset %q: %v", kind, id, err)
		}
	}
	_, err = pool.Exec(ctx, `INSERT INTO work_analyses (work_id, quality_score, confidence, rubric_version)
		SELECT id, 80, 0.9, 'v1' FROM works WHERE public_id = $1`, id)
	if err != nil {
		t.Fatalf("seed analysis %q: %v", id, err)
	}
}
