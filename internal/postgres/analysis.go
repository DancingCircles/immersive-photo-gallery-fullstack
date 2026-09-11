package postgres

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/analysis"
	"github.com/jackc/pgx/v5/pgxpool"
)

// AnalysisRepository persists simple image analysis and its retry metadata.
// It is deliberately not a queue: a failed work remains an ordinary draft.
type AnalysisRepository struct {
	pool  *pgxpool.Pool
	model string
}

func NewAnalysisRepository(pool *pgxpool.Pool, model string) *AnalysisRepository {
	return &AnalysisRepository{pool: pool, model: model}
}

func (r *AnalysisRepository) Save(ctx context.Context, workID string, result analysis.Result) error {
	tags, err := json.Marshal(result.Tags)
	if err != nil {
		return fmt.Errorf("postgres: encode analysis tags: %w", err)
	}
	rubric, err := json.Marshal(result.Rubric)
	if err != nil {
		return fmt.Errorf("postgres: encode analysis rubric: %w", err)
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: begin save analysis: %w", err)
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `INSERT INTO work_analyses (work_id,quality_score,confidence,tags,summary,rubric_version,provider,model_version,raw_response,ocr_text,rubric)
		VALUES ($1,$2,1,$3::jsonb,$4,'exhibition-v1','deepseek',$5,$6::jsonb,$7,$6::jsonb)
		ON CONFLICT (work_id) DO UPDATE SET quality_score=EXCLUDED.quality_score,confidence=EXCLUDED.confidence,tags=EXCLUDED.tags,summary=EXCLUDED.summary,rubric_version=EXCLUDED.rubric_version,provider=EXCLUDED.provider,model_version=EXCLUDED.model_version,raw_response=EXCLUDED.raw_response,ocr_text=EXCLUDED.ocr_text,rubric=EXCLUDED.rubric,created_at=now()`,
		workID, result.QualityScore, string(tags), result.Commentary, r.model, string(rubric), result.OCR)
	if err != nil {
		return fmt.Errorf("postgres: save analysis: %w", err)
	}
	if _, err = tx.Exec(ctx, `DELETE FROM work_analysis_failures WHERE work_id=$1`, workID); err != nil {
		return fmt.Errorf("postgres: clear analysis failure: %w", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: commit analysis: %w", err)
	}
	return nil
}

func (r *AnalysisRepository) RecordFailure(ctx context.Context, workID string, cause error) error {
	if cause == nil {
		return nil
	}
	_, err := r.pool.Exec(ctx, `INSERT INTO work_analysis_failures (work_id,last_error,next_attempt_at) VALUES ($1,$2,now()+interval '5 minutes')
		ON CONFLICT (work_id) DO UPDATE SET last_error=EXCLUDED.last_error,failed_at=now(),next_attempt_at=EXCLUDED.next_attempt_at`, workID, cause.Error())
	if err != nil {
		return fmt.Errorf("postgres: record analysis failure: %w", err)
	}
	return nil
}

// Pending returns unanalysed originals, including failed items once their
// short retry delay expires. It avoids a separate analysis queue.
func (r *AnalysisRepository) Pending(ctx context.Context, limit int) ([]analysis.StoredWork, error) {
	if limit < 1 {
		limit = 1
	}
	rows, err := r.pool.Query(ctx, `SELECT w.id, asset.object_key, asset.format
		FROM works w JOIN work_assets asset ON asset.work_id=w.id AND asset.kind='original'
		LEFT JOIN work_analyses analysis ON analysis.work_id=w.id
		LEFT JOIN work_analysis_failures failure ON failure.work_id=w.id
		WHERE (analysis.work_id IS NULL OR analysis.provider='none') AND (failure.work_id IS NULL OR failure.next_attempt_at <= now())
		ORDER BY COALESCE(failure.next_attempt_at,w.created_at),w.id LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("postgres: pending analyses: %w", err)
	}
	defer rows.Close()
	items := make([]analysis.StoredWork, 0, limit)
	for rows.Next() {
		var item analysis.StoredWork
		var format string
		if err := rows.Scan(&item.WorkID, &item.ObjectKey, &format); err != nil {
			return nil, fmt.Errorf("postgres: scan pending analysis: %w", err)
		}
		item.ContentType = "image/" + format
		if format == "jpg" {
			item.ContentType = "image/jpeg"
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres: iterate pending analyses: %w", err)
	}
	return items, nil
}

var _ analysis.Repository = (*AnalysisRepository)(nil)
var _ analysis.FailureRepository = (*AnalysisRepository)(nil)
var _ analysis.PendingRepository = (*AnalysisRepository)(nil)
