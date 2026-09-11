package postgres_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/analysis"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/content"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/postgres"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/recommendation"
)

func TestAnalysisRepositoryPersistsOCRAndClearsFailure(t *testing.T) {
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
	var workID string
	if err := pool.QueryRow(ctx, `INSERT INTO works (public_id,title,photographer_name) VALUES ('analysis-store','title','creator') RETURNING id`).Scan(&workID); err != nil {
		t.Fatal(err)
	}
	repository := postgres.NewAnalysisRepository(pool, "qwen-test")
	if err := repository.RecordFailure(ctx, workID, context.DeadlineExceeded); err != nil {
		t.Fatal(err)
	}
	result := analysis.Result{OCR: "GALLERY", Tags: []string{"city", "night", "blue"}, Commentary: "夜色中的城市节奏清晰。", QualityScore: 82.5, Rubric: analysis.ModelResult{VisualImpact: analysis.Criterion{Score: 90, Reason: "氛围"}}}
	if err := repository.Save(ctx, workID, result); err != nil {
		t.Fatal(err)
	}
	var ocr, tags, provider, model string
	if err := pool.QueryRow(ctx, `SELECT ocr_text,tags::text,provider,model_version FROM work_analyses WHERE work_id=$1`, workID).Scan(&ocr, &tags, &provider, &model); err != nil {
		t.Fatal(err)
	}
	if ocr != "GALLERY" || tags != `["city", "night", "blue"]` || provider != "deepseek" || model != "qwen-test" {
		t.Fatalf("stored = %q/%q/%q/%q", ocr, tags, provider, model)
	}
	var failures int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM work_analysis_failures WHERE work_id=$1`, workID).Scan(&failures); err != nil {
		t.Fatal(err)
	}
	if failures != 0 {
		t.Fatalf("failures = %d, want 0 after save", failures)
	}
}

func TestAnalysisRepositoryPendingIncludesDisabledBaseline(t *testing.T) {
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
	var workID string
	if err := pool.QueryRow(ctx, `INSERT INTO works (public_id,title,photographer_name) VALUES ('baseline-analysis','title','creator') RETURNING id`).Scan(&workID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO work_assets (work_id,kind,url,object_key,width,height,format) VALUES ($1,'original','https://example.com/original.jpg','originals/baseline.jpg',1200,800,'jpg')`, workID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO work_analyses (work_id,provider,quality_score,confidence,rubric_version) VALUES ($1,'none',0,0,'analysis-disabled-v1')`, workID); err != nil {
		t.Fatal(err)
	}
	items, err := postgres.NewAnalysisRepository(pool, "qwen-test").Pending(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].WorkID != workID || items[0].ObjectKey != "originals/baseline.jpg" || items[0].ContentType != "image/jpeg" {
		t.Fatalf("pending = %+v", items)
	}
}

func TestRecommendationRepositoryGeneratesReadablePartialSnapshot(t *testing.T) {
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
	seedWork(t, ctx, pool, "score-80", "published", time.Now().UTC())
	seedWork(t, ctx, pool, "score-90", "published", time.Now().UTC())
	if _, err := pool.Exec(ctx, `UPDATE work_analyses SET quality_score=90 WHERE work_id=(SELECT id FROM works WHERE public_id='score-90')`); err != nil {
		t.Fatal(err)
	}
	service := recommendation.NewService(postgres.NewRecommendationRepository(pool))
	if err := service.Generate(ctx, time.Date(2026, 9, 10, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	current, err := content.NewService(postgres.NewContentRepository(pool)).GetCurrentRecommendation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(current.Items) != 2 || current.Items[0].Work.ID != "score-90" {
		t.Fatalf("current = %+v", current)
	}
}

func TestRecommendationRepositoryFillsEmptySnapshotWhenCandidatesArriveLater(t *testing.T) {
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
	seedWork(t, ctx, pool, "late-score", "published", time.Now().UTC())

	date := "2026-09-10"
	if _, err := pool.Exec(ctx, `INSERT INTO recommendations (recommendation_date,status,published_at) VALUES ($1,'published',now())`, date); err != nil {
		t.Fatal(err)
	}
	service := recommendation.NewService(postgres.NewRecommendationRepository(pool))
	if err := service.Generate(ctx, time.Date(2026, 9, 10, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if err := service.Generate(ctx, time.Date(2026, 9, 10, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM recommendation_items item JOIN recommendations snapshot ON snapshot.id=item.recommendation_id WHERE snapshot.recommendation_date=$1`, date).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("snapshot items = %d, want 1", count)
	}
}

func TestIngestionRepositoryPublishesAndUnpublishesWork(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `INSERT INTO works (public_id,title,photographer_name) VALUES ('publishable','title','creator')`); err != nil {
		t.Fatal(err)
	}
	repository := postgres.NewIngestionRepository(pool)
	if err := repository.SetWorkStatus(ctx, "publishable", "published"); err != nil {
		t.Fatal(err)
	}
	var status string
	var publishedAt *time.Time
	if err := pool.QueryRow(ctx, `SELECT status,published_at FROM works WHERE public_id='publishable'`).Scan(&status, &publishedAt); err != nil {
		t.Fatal(err)
	}
	if status != "published" || publishedAt == nil {
		t.Fatalf("published work = %q/%v", status, publishedAt)
	}
	if err := repository.SetWorkStatus(ctx, "publishable", "draft"); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT status,published_at FROM works WHERE public_id='publishable'`).Scan(&status, &publishedAt); err != nil {
		t.Fatal(err)
	}
	if status != "draft" || publishedAt != nil {
		t.Fatalf("unpublished work = %q/%v", status, publishedAt)
	}
}
