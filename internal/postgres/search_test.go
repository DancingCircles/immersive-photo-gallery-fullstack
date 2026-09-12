package postgres_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"testing"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/postgres"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/storage"
)

func TestRebuildSearchDocumentsFallsBackToTextForLegacyAssets(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `TRUNCATE work_search_documents, work_assets, works CASCADE`); err != nil {
		t.Fatal(err)
	}

	var workID string
	if err := pool.QueryRow(ctx, `INSERT INTO works (public_id, status, title, photographer_name) VALUES ('legacy-search', 'published', 'Legacy title', 'Photographer') RETURNING id`).Scan(&workID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO work_assets (work_id, kind, url, width, height, format) VALUES ($1, 'display', 'https://example.test/legacy.webp', 1, 1, 'webp')`, workID); err != nil {
		t.Fatal(err)
	}

	provider := &unexpectedImageEmbedding{}
	repository := postgres.NewAnalysisRepositoryWithEmbeddingAndMedia(pool, "test", provider, unexpectedReader{})
	if err := repository.RebuildSearchDocuments(ctx); err != nil {
		t.Fatalf("RebuildSearchDocuments() error = %v", err)
	}
	if provider.called {
		t.Fatal("image embedding should not run when legacy assets have no object_key")
	}

	var text string
	var hasVector bool
	if err := pool.QueryRow(ctx, `SELECT search_text, embedding IS NOT NULL FROM work_search_documents WHERE work_id=$1`, workID).Scan(&text, &hasVector); err != nil {
		t.Fatal(err)
	}
	if text == "" || hasVector {
		t.Fatalf("legacy document = text %q, hasVector %t; want text-only index", text, hasVector)
	}
}

type unexpectedImageEmbedding struct{ called bool }

func (p *unexpectedImageEmbedding) Embed(context.Context, string) ([]float32, error) {
	return nil, fmt.Errorf("text embedding should not run")
}

func (p *unexpectedImageEmbedding) EmbedImage(context.Context, []byte, string) ([]float32, error) {
	p.called = true
	return nil, fmt.Errorf("image embedding should not run")
}

type unexpectedReader struct{}

func (unexpectedReader) Open(context.Context, string) (io.ReadCloser, storage.Object, error) {
	return nil, storage.Object{}, fmt.Errorf("object store should not be read")
}
