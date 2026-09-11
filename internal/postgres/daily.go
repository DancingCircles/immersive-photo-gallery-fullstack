package postgres

import (
	"context"
	"fmt"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/daily"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type DailyRepository struct{ pool *pgxpool.Pool }

func NewDailyRepository(pool *pgxpool.Pool) *DailyRepository { return &DailyRepository{pool: pool} }
func (r *DailyRepository) Start(ctx context.Context, date, theme string, target, limit int) (daily.Batch, bool, error) {
	// A later batch is the terminal boundary for an unfinished older day. Its
	// accepted works may still reach the gallery, but it can never replace a
	// daily recommendation with fewer than the required target.
	if _, err := r.pool.Exec(ctx, `UPDATE ingestion_batches SET state='incomplete',completed_at=COALESCE(completed_at,now()) WHERE batch_date < $1 AND state IN ('collecting','processing')`, date); err != nil {
		return daily.Batch{}, false, fmt.Errorf("postgres: close stale daily batches: %w", err)
	}
	var batch daily.Batch
	err := r.pool.QueryRow(ctx, `INSERT INTO ingestion_batches (batch_date,theme,target_count,candidate_limit) VALUES ($1,$2,$3,$4) ON CONFLICT (batch_date) DO NOTHING RETURNING id,batch_date::text,theme,target_count,candidate_limit`, date, theme, target, limit).Scan(&batch.ID, &batch.Date, &batch.Theme, &batch.Target, &batch.CandidateLimit)
	if err == nil {
		return batch, true, nil
	}
	if err != pgx.ErrNoRows {
		return daily.Batch{}, false, fmt.Errorf("postgres: start daily batch: %w", err)
	}
	err = r.pool.QueryRow(ctx, `SELECT id,batch_date::text,theme,target_count,candidate_limit FROM ingestion_batches WHERE batch_date=$1`, date).Scan(&batch.ID, &batch.Date, &batch.Theme, &batch.Target, &batch.CandidateLimit)
	if err != nil {
		return daily.Batch{}, false, fmt.Errorf("postgres: load daily batch: %w", err)
	}
	return batch, false, nil
}
func (r *DailyRepository) Attach(ctx context.Context, batchID, sourceID string) error {
	_, err := r.pool.Exec(ctx, `INSERT INTO daily_batch_items (batch_id,source_item_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, batchID, sourceID)
	if err != nil {
		return fmt.Errorf("postgres: attach daily source: %w", err)
	}
	return nil
}
func (r *DailyRepository) Refresh(ctx context.Context, date string) (bool, error) {
	var ready bool
	err := r.pool.QueryRow(ctx, `WITH updated AS (UPDATE ingestion_batches batch SET state='ready',completed_at=COALESCE(completed_at,now()) WHERE batch_date=$1 AND state<>'ready' AND (SELECT count(*) FROM works WHERE ingestion_batch_id=batch.id AND status='published')>=batch.target_count RETURNING id) SELECT EXISTS(SELECT 1 FROM updated) OR EXISTS(SELECT 1 FROM ingestion_batches WHERE batch_date=$1 AND state='ready')`, date).Scan(&ready)
	if err != nil {
		return false, fmt.Errorf("postgres: refresh daily batch: %w", err)
	}
	return ready, nil
}

var _ daily.BatchRepository = (*DailyRepository)(nil)
