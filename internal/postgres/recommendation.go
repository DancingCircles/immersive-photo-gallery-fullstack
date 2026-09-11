package postgres

import (
	"context"
	"fmt"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/recommendation"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RecommendationRepository owns candidate ranking and immutable snapshots.
type RecommendationRepository struct{ pool *pgxpool.Pool }

func NewRecommendationRepository(pool *pgxpool.Pool) *RecommendationRepository {
	return &RecommendationRepository{pool: pool}
}

func (r *RecommendationRepository) Candidates(ctx context.Context, date string) ([]recommendation.Candidate, error) {
	rows, err := r.pool.Query(ctx, `SELECT w.id, analysis.quality_score, analysis.confidence, w.created_at
		FROM works w JOIN work_analyses analysis ON analysis.work_id=w.id
		JOIN ingestion_batches batch ON batch.id=w.ingestion_batch_id
		WHERE w.status='published' AND batch.state='ready' AND batch.batch_date=$1
		ORDER BY w.created_at,w.id`, date)
	if err != nil {
		return nil, fmt.Errorf("postgres: recommendation candidates: %w", err)
	}
	defer rows.Close()
	items := make([]recommendation.Candidate, 0)
	for rows.Next() {
		var item recommendation.Candidate
		if err := rows.Scan(&item.WorkID, &item.QualityScore, &item.Confidence, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("postgres: scan recommendation candidate: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres: iterate recommendation candidates: %w", err)
	}
	return items, nil
}

func (r *RecommendationRepository) Save(ctx context.Context, date string, items []recommendation.Item) error {
	const generationVersion = 2
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: begin recommendation: %w", err)
	}
	defer tx.Rollback(ctx)
	var (
		id         string
		shouldSave bool
	)
	err = tx.QueryRow(ctx, `INSERT INTO recommendations (recommendation_date,status,published_at,generation_version) VALUES ($1,'published',now(),$2) ON CONFLICT (recommendation_date) DO NOTHING RETURNING id`, date, generationVersion).Scan(&id)
	if err == nil {
		shouldSave = true
	} else if err == pgx.ErrNoRows {
		var existingVersion int
		err = tx.QueryRow(ctx, `SELECT id,generation_version FROM recommendations WHERE recommendation_date=$1 FOR UPDATE`, date).Scan(&id, &existingVersion)
		if err == nil && existingVersion < generationVersion {
			if _, err = tx.Exec(ctx, `DELETE FROM recommendation_items WHERE recommendation_id=$1`, id); err == nil {
				_, err = tx.Exec(ctx, `UPDATE recommendations SET status='published',published_at=now(),generation_version=$2 WHERE id=$1`, id, generationVersion)
			}
			shouldSave = err == nil
		}
	}
	if err == nil && shouldSave {
		for position, item := range items {
			if _, err := tx.Exec(ctx, `INSERT INTO recommendation_items (recommendation_id,work_id,position,reason) VALUES ($1,$2,$3,$4)`, id, item.WorkID, position+1, item.Reason); err != nil {
				return fmt.Errorf("postgres: save recommendation item: %w", err)
			}
		}
	} else if err != nil {
		return fmt.Errorf("postgres: create recommendation: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: commit recommendation: %w", err)
	}
	return nil
}

var _ recommendation.Repository = (*RecommendationRepository)(nil)
