package postgres_test

import (
	"context"
	"os"
	"testing"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/enrichment"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/postgres"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestEnrichmentPublicationHonorsExactDailyCap(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `TRUNCATE recommendation_items, recommendations, work_enrichment_jobs, work_interpretations, work_search_documents, work_tags, tags, work_analyses, work_attributions, work_assets, works, rejection_records, ingestion_jobs, daily_batch_items, source_items, ingestion_batches CASCADE`); err != nil {
		t.Fatal(err)
	}

	var batchID string
	if err := pool.QueryRow(ctx, `INSERT INTO ingestion_batches (batch_date,theme,target_count,candidate_limit) VALUES ('2026-09-20','test',1,25) RETURNING id`).Scan(&batchID); err != nil {
		t.Fatal(err)
	}
	first := insertClaimedInterpretation(t, ctx, pool, batchID, "daily-cap-first")
	var sourceID string
	if err := pool.QueryRow(ctx, `INSERT INTO source_items (provider,external_id,source_url,media_url,creator_name,license_name,license_url) VALUES ('test','cap-pending','https://example.test/source','https://example.test/media','creator','CC BY','https://example.test/license') RETURNING id`).Scan(&sourceID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO ingestion_jobs (source_item_id) VALUES ($1)`, sourceID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO daily_batch_items (batch_id,source_item_id) VALUES ($1,$2)`, batchID, sourceID); err != nil {
		t.Fatal(err)
	}

	repository := postgres.NewEnrichmentRepository(pool)
	if err := repository.Succeeded(ctx, enrichment.Job{WorkID: first, Skill: enrichment.AIInterpretation}); err != nil {
		t.Fatal(err)
	}
	var status, batchState, jobState string
	if err := pool.QueryRow(ctx, `SELECT status FROM works WHERE id=$1`, first).Scan(&status); err != nil || status != "published" {
		t.Fatalf("first work status = %q, %v; want published", status, err)
	}
	if err := pool.QueryRow(ctx, `SELECT state FROM ingestion_batches WHERE id=$1`, batchID).Scan(&batchState); err != nil || batchState != "ready" {
		t.Fatalf("batch state = %q, %v; want ready", batchState, err)
	}
	if err := pool.QueryRow(ctx, `SELECT state FROM ingestion_jobs WHERE source_item_id=$1`, sourceID).Scan(&jobState); err != nil || jobState != "rejected" {
		t.Fatalf("pending job state = %q, %v; want rejected", jobState, err)
	}

	second := insertClaimedInterpretation(t, ctx, pool, batchID, "daily-cap-overflow")
	if err := repository.Succeeded(ctx, enrichment.Job{WorkID: second, Skill: enrichment.AIInterpretation}); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT status FROM works WHERE id=$1`, second).Scan(&status); err != nil || status != "draft" {
		t.Fatalf("overflow work status = %q, %v; want draft", status, err)
	}
}

func insertClaimedInterpretation(t *testing.T, ctx context.Context, pool *pgxpool.Pool, batchID, publicID string) string {
	t.Helper()
	var workID string
	if err := pool.QueryRow(ctx, `INSERT INTO works (public_id,status,title,photographer_name,ingestion_batch_id) VALUES ($1,'draft',$1,'creator',$2) RETURNING id`, publicID, batchID).Scan(&workID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO work_enrichment_jobs (work_id,skill,state,lease_owner,lease_until) VALUES ($1,'ai-interpretation','claimed','test',now()+interval '2 minutes')`, workID); err != nil {
		t.Fatal(err)
	}
	return workID
}
