package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/recommendation"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RecommendationRepository owns candidate ranking and immutable snapshots.
type RecommendationRepository struct{ pool *pgxpool.Pool }

func NewRecommendationRepository(pool *pgxpool.Pool) *RecommendationRepository {
	return &RecommendationRepository{pool: pool}
}

func (r *RecommendationRepository) Candidates(ctx context.Context, since time.Time) ([]recommendation.Candidate, error) {
	rows, err := r.pool.Query(ctx, `SELECT w.id, analysis.quality_score, analysis.confidence, w.published_at
		FROM works w JOIN work_analyses analysis ON analysis.work_id=w.id
		WHERE w.status='published' AND w.published_at >= $1
		ORDER BY w.published_at DESC,w.id`, since)
	if err != nil {
		return nil, fmt.Errorf("postgres: recommendation candidates: %w", err)
	}
	defer rows.Close()
	items := make([]recommendation.Candidate, 0)
	for rows.Next() {
		var item recommendation.Candidate
		if err := rows.Scan(&item.WorkID, &item.QualityScore, &item.Confidence, &item.PublishedAt); err != nil {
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
	const generationVersion = 3
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: begin recommendation: %w", err)
	}
	defer tx.Rollback(ctx)
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO recommendations (recommendation_date,status,published_at,generation_version) VALUES ($1,'published',now(),$2)
		ON CONFLICT (recommendation_date) DO NOTHING
		RETURNING id`, date, generationVersion).Scan(&id)
	if err == nil {
		for position, item := range items {
			if _, err := tx.Exec(ctx, `INSERT INTO recommendation_items (recommendation_id,work_id,position,reason) VALUES ($1,$2,$3,$4)`, id, item.WorkID, position+1, item.Reason); err != nil {
				return fmt.Errorf("postgres: save recommendation item: %w", err)
			}
		}
	} else if err != pgx.ErrNoRows {
		return fmt.Errorf("postgres: create recommendation: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: commit recommendation: %w", err)
	}
	return nil
}

var _ recommendation.Repository = (*RecommendationRepository)(nil)
