package postgres

import (
	"context"
	"fmt"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/daily"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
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
func (r *DailyRepository) AttachedCount(ctx context.Context, batchID string) (int, error) {
	var count int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM daily_batch_items WHERE batch_id=$1`, batchID).Scan(&count); err != nil {
		return 0, fmt.Errorf("postgres: count attached daily sources: %w", err)
	}
	return count, nil
}
func (r *DailyRepository) ActiveCount(ctx context.Context, batchID string) (int, error) {
	var count int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM daily_batch_items item JOIN ingestion_jobs job ON job.source_item_id=item.source_item_id WHERE item.batch_id=$1 AND job.state IN ('queued','claimed')`, batchID).Scan(&count); err != nil {
		return 0, fmt.Errorf("postgres: count active daily candidates: %w", err)
	}
	return count, nil
}
func (r *DailyRepository) Refresh(ctx context.Context, date string) (bool, error) {
	var ready bool
	err := r.pool.QueryRow(ctx, `WITH updated AS (UPDATE ingestion_batches batch SET state='ready',completed_at=COALESCE(completed_at,now()) WHERE batch_date=$1 AND state<>'ready' AND (SELECT count(*) FROM works WHERE ingestion_batch_id=batch.id AND status='published')>=batch.target_count RETURNING id) SELECT EXISTS(SELECT 1 FROM updated) OR EXISTS(SELECT 1 FROM ingestion_batches WHERE batch_date=$1 AND state='ready')`, date).Scan(&ready)
	if err != nil {
		return false, fmt.Errorf("postgres: refresh daily batch: %w", err)
	}
	return ready, nil
}

// DiscardPending stops queued candidates after a batch reaches its published
// target. They have not been downloaded yet, so this saves all downstream
// storage and model work while retaining a metadata-only audit record.
func (r *DailyRepository) DiscardPending(ctx context.Context, date string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: begin discard daily candidates: %w", err)
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT job.id,job.source_item_id,job.attempt_count
		FROM ingestion_jobs job
		JOIN daily_batch_items item ON item.source_item_id=job.source_item_id
		JOIN ingestion_batches batch ON batch.id=item.batch_id
		WHERE batch.batch_date=$1 AND batch.state='ready' AND job.state='queued'
		FOR UPDATE OF job`, date)
	if err != nil {
		return fmt.Errorf("postgres: list pending daily candidates: %w", err)
	}
	type pending struct {
		jobID, sourceID string
		attempts        int
	}
	items := make([]pending, 0)
	for rows.Next() {
		var item pending
		if err := rows.Scan(&item.jobID, &item.sourceID, &item.attempts); err != nil {
			rows.Close()
			return fmt.Errorf("postgres: scan pending daily candidate: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("postgres: iterate pending daily candidates: %w", err)
	}
	rows.Close()
	for _, item := range items {
		if _, err := tx.Exec(ctx, `INSERT INTO rejection_records (source_item_id,reason_code,attempt_count) VALUES ($1,$2,$3)`, item.sourceID, ingestion.RejectionDailyTargetReached, item.attempts); err != nil {
			return fmt.Errorf("postgres: record skipped daily candidate: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE ingestion_jobs SET state='rejected',lease_owner=NULL,lease_until=NULL WHERE id=$1`, item.jobID); err != nil {
			return fmt.Errorf("postgres: reject pending daily candidate: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE source_items SET state='rejected' WHERE id=$1`, item.sourceID); err != nil {
			return fmt.Errorf("postgres: reject pending daily source: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: commit discard daily candidates: %w", err)
	}
	return nil
}

var _ daily.BatchRepository = (*DailyRepository)(nil)
