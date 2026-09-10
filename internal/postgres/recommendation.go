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

func (r *RecommendationRepository) Candidates(ctx context.Context) ([]recommendation.Candidate, error) {
	rows, err := r.pool.Query(ctx, `SELECT w.id, analysis.quality_score, COALESCE(MAX(snapshot.recommendation_date)::timestamptz,'epoch'::timestamptz)
		FROM works w JOIN work_analyses analysis ON analysis.work_id=w.id
		LEFT JOIN recommendation_items item ON item.work_id=w.id
		LEFT JOIN recommendations snapshot ON snapshot.id=item.recommendation_id AND snapshot.status='published'
		WHERE w.status='published'
		GROUP BY w.id,analysis.quality_score`)
	if err != nil {
		return nil, fmt.Errorf("postgres: recommendation candidates: %w", err)
	}
	defer rows.Close()
	items := make([]recommendation.Candidate, 0)
	for rows.Next() {
		var item recommendation.Candidate
		if err := rows.Scan(&item.WorkID, &item.QualityScore, &item.LastRecommendedAt); err != nil {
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
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: begin recommendation: %w", err)
	}
	defer tx.Rollback(ctx)
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO recommendations (recommendation_date,status,published_at) VALUES ($1,'published',now()) ON CONFLICT (recommendation_date) DO NOTHING RETURNING id`, date).Scan(&id)
	if err == pgx.ErrNoRows {
		err = tx.QueryRow(ctx, `SELECT snapshot.id FROM recommendations snapshot
			WHERE snapshot.recommendation_date=$1
			AND NOT EXISTS (SELECT 1 FROM recommendation_items item WHERE item.recommendation_id=snapshot.id)
			FOR UPDATE`, date).Scan(&id)
	}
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
