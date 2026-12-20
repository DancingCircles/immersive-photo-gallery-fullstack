package postgres

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/search"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/storage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// refreshSearchDocument rebuilds the searchable text from durable work fields.
// It is deliberately idempotent so analysis and interpretation retries are safe.

const maxSearchImageBytes = 10 << 20

// errNoSearchImage is returned when a legacy work has no object-store-backed
// asset. Such work can still be indexed lexically, but cannot receive an
// image vector.
var errNoSearchImage = errors.New("postgres: no object-store search image")

func refreshSearchDocument(ctx context.Context, pool *pgxpool.Pool, workID string, embedding search.EmbeddingProvider, images storage.Reader) error {
	text, err := loadSearchText(ctx, pool, workID)
	if err != nil {
		return err
	}
	if embedding == nil {
		return saveSearchText(ctx, pool, workID, text)
	}
	if imageEmbedding, ok := embedding.(search.ImageEmbeddingProvider); ok && images != nil {
		targetModel := embeddingLabel(embedding, true)
		var currentModel string
		var hasVector bool
		err := pool.QueryRow(ctx, `SELECT embedding_model, embedding IS NOT NULL FROM work_search_documents WHERE work_id=$1`, workID).Scan(&currentModel, &hasVector)
		if err == nil && currentModel == targetModel && hasVector {
			return saveSearchText(ctx, pool, workID, text)
		}
		if err != nil && err != pgx.ErrNoRows {
			return fmt.Errorf("postgres: load search vector state: %w", err)
		}
		data, contentType, err := loadSearchImage(ctx, pool, workID, images)
		if err != nil {
			if errors.Is(err, errNoSearchImage) {
				return saveSearchText(ctx, pool, workID, text)
			}
			return err
		}
		vector, err := imageEmbedding.EmbedImage(ctx, data, contentType)
		if err != nil {
			return fmt.Errorf("postgres: embed search image: %w", err)
		}
		return saveSearchVector(ctx, pool, workID, text, vector, targetModel)
	}

	vector, err := embedding.Embed(ctx, text)
	if err != nil {
		return fmt.Errorf("postgres: embed search document: %w", err)
	}
	return saveSearchVector(ctx, pool, workID, text, vector, embeddingLabel(embedding, false))
}

func loadSearchText(ctx context.Context, pool *pgxpool.Pool, workID string) (string, error) {
	var text string
	err := pool.QueryRow(ctx, `
		SELECT trim(concat_ws(' ',
			work.title,
			work.description,
			work.photographer_name,
			COALESCE(interpretation.content, ''),
			COALESCE(interpretation.localized_title, ''),
			COALESCE(interpretation.localized_description, ''),
			COALESCE(analysis.summary, ''),
			COALESCE(analysis.ocr_text, ''),
			COALESCE(analysis.tags::text, ''),
			COALESCE(analysis.rubric->'tags', '[]'::jsonb)::text,
			COALESCE(tags.labels, '')
		))
		FROM works work
		LEFT JOIN work_analyses analysis ON analysis.work_id = work.id
		LEFT JOIN work_interpretations interpretation ON interpretation.work_id = work.id
		LEFT JOIN (
			SELECT work_tags.work_id, string_agg(tags.label, ' ' ORDER BY tags.group_name, tags.slug) AS labels
			FROM work_tags JOIN tags ON tags.id = work_tags.tag_id
			GROUP BY work_tags.work_id
		) tags ON tags.work_id = work.id
		WHERE work.id = $1`, workID).Scan(&text)
	if err != nil {
		return "", fmt.Errorf("postgres: load search document: %w", err)
	}
	return text, nil
}

func saveSearchText(ctx context.Context, pool *pgxpool.Pool, workID, text string) error {
	_, err := pool.Exec(ctx, `INSERT INTO work_search_documents (work_id, search_text, updated_at) VALUES ($1,$2,now()) ON CONFLICT (work_id) DO UPDATE SET search_text=EXCLUDED.search_text, updated_at=now()`, workID, text)
	if err != nil {
		return fmt.Errorf("postgres: refresh search document: %w", err)
	}
	return nil
}

func saveSearchVector(ctx context.Context, pool *pgxpool.Pool, workID, text string, vector []float32, embeddingModel string) error {
	_, err := pool.Exec(ctx, `INSERT INTO work_search_documents (work_id, search_text, embedding, embedding_model, updated_at) VALUES ($1,$2,$3::vector,$4,now()) ON CONFLICT (work_id) DO UPDATE SET search_text=EXCLUDED.search_text, embedding=EXCLUDED.embedding, embedding_model=EXCLUDED.embedding_model, updated_at=now()`, workID, text, vectorLiteral(vector), embeddingModel)
	if err != nil {
		return fmt.Errorf("postgres: save embedded search document: %w", err)
	}
	return nil
}

func loadSearchImage(ctx context.Context, pool *pgxpool.Pool, workID string, images storage.Reader) ([]byte, string, error) {
	var key, format string
	err := pool.QueryRow(ctx, `
		SELECT object_key, format
		FROM work_assets
		WHERE work_id=$1 AND NULLIF(object_key, '') IS NOT NULL
		ORDER BY CASE kind WHEN 'display' THEN 0 WHEN 'original' THEN 1 ELSE 2 END
		LIMIT 1`, workID).Scan(&key, &format)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, "", errNoSearchImage
		}
		return nil, "", fmt.Errorf("postgres: find search image: %w", err)
	}
	body, object, err := images.Open(ctx, key)
	if err != nil {
		return nil, "", fmt.Errorf("postgres: open search image: %w", err)
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, maxSearchImageBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("postgres: read search image: %w", err)
	}
	if len(data) > maxSearchImageBytes {
		return nil, "", fmt.Errorf("postgres: search image exceeds %d bytes", maxSearchImageBytes)
	}
	contentType := strings.TrimSpace(object.ContentType)
	if contentType == "" {
		contentType = imageContentType(format)
	}
	return data, contentType, nil
}

func imageContentType(format string) string {
	switch strings.ToLower(strings.TrimPrefix(strings.TrimSpace(format), ".")) {
	case "jpg", "jpeg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "webp":
		return "image/webp"
	case "bmp":
		return "image/bmp"
	default:
		return "image/" + strings.ToLower(strings.TrimPrefix(strings.TrimSpace(format), "."))
	}
}

func rebuildSearchDocuments(ctx context.Context, pool *pgxpool.Pool, embedding search.EmbeddingProvider, images storage.Reader) error {
	rows, err := pool.Query(ctx, `
		SELECT works.id
		FROM works
		ORDER BY works.id`)
	if err != nil {
		return fmt.Errorf("postgres: list search documents: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var workID string
		if err := rows.Scan(&workID); err != nil {
			return fmt.Errorf("postgres: scan search document work: %w", err)
		}
		if err := refreshSearchDocument(ctx, pool, workID, embedding, images); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("postgres: iterate search documents: %w", err)
	}
	return nil
}

func embeddingLabel(provider search.EmbeddingProvider, image bool) string {
	model := "configured"
	if named, ok := provider.(search.NamedEmbeddingProvider); ok && strings.TrimSpace(named.EmbeddingModel()) != "" {
		model = strings.TrimSpace(named.EmbeddingModel())
	}
	if image {
		return "image:" + model
	}
	return "text:" + model
}
