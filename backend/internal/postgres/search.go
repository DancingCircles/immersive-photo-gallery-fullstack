package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// refreshSearchDocument rebuilds the searchable text from durable work fields.
// It is deliberately idempotent so analysis and interpretation retries are safe.
func refreshSearchDocument(ctx context.Context, tx pgx.Tx, workID string) error {
	text, err := loadSearchText(ctx, tx, workID)
	if err != nil {
		return err
	}
	return saveSearchText(ctx, tx, workID, text)
}

func loadSearchText(ctx context.Context, tx pgx.Tx, workID string) (string, error) {
	var text string
	err := tx.QueryRow(ctx, `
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

func saveSearchText(ctx context.Context, tx pgx.Tx, workID, text string) error {
	_, err := tx.Exec(ctx, `INSERT INTO work_search_documents (work_id, search_text, updated_at) VALUES ($1,$2,now()) ON CONFLICT (work_id) DO UPDATE SET search_text=EXCLUDED.search_text, updated_at=now()`, workID, text)
	if err != nil {
		return fmt.Errorf("postgres: refresh search document: %w", err)
	}
	return nil
}
