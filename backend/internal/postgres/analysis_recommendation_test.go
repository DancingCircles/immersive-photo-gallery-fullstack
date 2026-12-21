package postgres_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/analysis"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/content"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/postgres"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/recommendation"
)

func TestAnalysisRepositoryPersistsOCRAndControlledTags(t *testing.T) {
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
	repository := postgres.NewAnalysisRepository(pool, "deepseek-test")
	validInterpretation := strings.Repeat("雾中森林", 35)
	result := analysis.Result{OCR: "GALLERY", Tags: []string{"city", "night", "blue"}, QualityScore: 82.5, Confidence: .8, Rubric: analysis.ModelResult{Composition: analysis.Criterion{Score: 90, Reason: "构图"}}}
	if err := repository.Save(ctx, workID, result); err != nil {
		t.Fatal(err)
	}
	var ocr, tags, provider, model string
	if err := pool.QueryRow(ctx, `SELECT ocr_text,tags::text,provider,model_version FROM work_analyses WHERE work_id=$1`, workID).Scan(&ocr, &tags, &provider, &model); err != nil {
		t.Fatal(err)
	}
	if ocr != "GALLERY" || tags != `["city", "night", "blue"]` || provider != "deepseek" || model != "deepseek-test" {
		t.Fatalf("stored = %q/%q/%q/%q", ocr, tags, provider, model)
	}
	if err := repository.SaveInterpretation(ctx, workID, analysis.Interpretation{Content: validInterpretation}); err != nil {
		t.Fatal(err)
	}
	var indexed string
	if err := pool.QueryRow(ctx, "SELECT search_text FROM work_search_documents WHERE work_id=$1", workID).Scan(&indexed); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(indexed, "GALLERY") || !strings.Contains(indexed, "雾中森林") {
		t.Fatalf("incomplete search document: %q", indexed)
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE work_search_documents ADD CONSTRAINT test_index_reject CHECK (search_text NOT LIKE '%reject-index%')"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, err := pool.Exec(ctx, "ALTER TABLE work_search_documents DROP CONSTRAINT IF EXISTS test_index_reject")
		if err != nil {
			t.Error(err)
		}
	})
	if err := repository.SaveInterpretation(ctx, workID, analysis.Interpretation{Content: "reject-index" + strings.Repeat("雾", 140)}); err == nil {
		t.Fatal("index failure should fail the interpretation write")
	}
	var interpretation string
	if err := pool.QueryRow(ctx, "SELECT content FROM work_interpretations WHERE work_id=$1", workID).Scan(&interpretation); err != nil {
		t.Fatal(err)
	}
	if interpretation != validInterpretation {
		t.Fatalf("index failure did not roll back interpretation: %q", interpretation)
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
	if err := service.Generate(ctx, time.Date(2026, 9, 11, 0, 0, 0, 0, time.UTC)); err != nil {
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

func TestRecommendationRepositoryLeavesPublishedSnapshotImmutable(t *testing.T) {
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
	if count != 0 {
		t.Fatalf("snapshot items = %d, want immutable empty snapshot", count)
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
