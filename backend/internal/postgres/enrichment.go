package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/enrichment"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type EnrichmentRepository struct{ pool *pgxpool.Pool }

func NewEnrichmentRepository(pool *pgxpool.Pool) *EnrichmentRepository {
	return &EnrichmentRepository{pool: pool}
}

func (r *EnrichmentRepository) Claim(ctx context.Context, owner string, lease time.Duration) (enrichment.Job, error) {
	const q = `WITH candidate AS (
		SELECT job.work_id,job.skill FROM work_enrichment_jobs job
		JOIN works work ON work.id=job.work_id
		LEFT JOIN ingestion_batches batch ON batch.id=work.ingestion_batch_id
		WHERE ((job.state='queued' AND job.next_attempt_at<=now()) OR (job.state='claimed' AND job.lease_until<now()))
		AND job.attempt_count < 5
		AND (job.skill='aesthetic-scoring' OR EXISTS (
			SELECT 1 FROM work_enrichment_jobs scorer
			WHERE scorer.work_id=job.work_id AND scorer.skill='aesthetic-scoring' AND scorer.state='succeeded'
		))
		ORDER BY CASE WHEN batch.batch_date=(now() AT TIME ZONE 'Asia/Shanghai')::date THEN 0 ELSE 1 END, job.next_attempt_at, job.work_id, job.skill FOR UPDATE OF job SKIP LOCKED LIMIT 1
	), claimed AS (
		UPDATE work_enrichment_jobs job SET state='claimed',attempt_count=attempt_count+1,lease_owner=$1,lease_until=now()+$2::interval,updated_at=now()
		FROM candidate WHERE job.work_id=candidate.work_id AND job.skill=candidate.skill
		RETURNING job.work_id,job.skill,job.attempt_count,job.next_attempt_at
	) SELECT claim.work_id,claim.skill,asset.object_key,asset.format,work.title,work.description,claim.attempt_count,claim.next_attempt_at
	FROM claimed claim JOIN works work ON work.id=claim.work_id
	JOIN work_assets asset ON asset.work_id=claim.work_id AND asset.kind='original'`
	var job enrichment.Job
	var format string
	err := r.pool.QueryRow(ctx, q, owner, lease.String()).Scan(&job.WorkID, &job.Skill, &job.ObjectKey, &format, &job.Title, &job.Description, &job.AttemptCount, &job.NextAttemptAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return enrichment.Job{}, enrichment.ErrNoJob
	}
	if err != nil {
		return enrichment.Job{}, fmt.Errorf("postgres: claim enrichment: %w", err)
	}
	job.ContentType = "image/" + format
	if format == "jpg" {
		job.ContentType = "image/jpeg"
	}
	return job, nil
}

func (r *EnrichmentRepository) Succeeded(ctx context.Context, job enrichment.Job) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: begin enrichment success: %w", err)
	}
	defer tx.Rollback(ctx)
	command, err := tx.Exec(ctx, `UPDATE work_enrichment_jobs SET state='succeeded',lease_owner=NULL,lease_until=NULL,last_error='',updated_at=now() WHERE work_id=$1 AND skill=$2 AND state='claimed'`, job.WorkID, job.Skill)
	if err != nil || command.RowsAffected() != 1 {
		if err != nil {
			return fmt.Errorf("postgres: complete enrichment: %w", err)
		}
		return fmt.Errorf("postgres: enrichment transition rejected")
	}
	var batchID string
	var target int
	err = tx.QueryRow(ctx, `SELECT batch.id,batch.target_count
		FROM works work JOIN ingestion_batches batch ON batch.id=work.ingestion_batch_id
		WHERE work.id=$1 FOR UPDATE OF batch`, job.WorkID).Scan(&batchID, &target)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("postgres: load daily publication limit: %w", err)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err = tx.Exec(ctx, `UPDATE works SET status='published',published_at=COALESCE(published_at,now()),updated_at=now()
			WHERE id=$1 AND status='draft' AND NOT EXISTS (SELECT 1 FROM work_enrichment_jobs WHERE work_id=$1 AND state<>'succeeded')`, job.WorkID); err != nil {
			return fmt.Errorf("postgres: publish enriched work: %w", err)
		}
		return tx.Commit(ctx)
	}

	var published int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM works WHERE ingestion_batch_id=$1 AND status='published'`, batchID).Scan(&published); err != nil {
		return fmt.Errorf("postgres: count daily published works: %w", err)
	}
	if published >= target {
		// The work and its completed enrichment remain as a private draft, but
		// cannot leak past the exact daily publication cap.
		return tx.Commit(ctx)
	}
	if _, err = tx.Exec(ctx, `UPDATE works SET status='published',published_at=COALESCE(published_at,now()),updated_at=now()
		WHERE id=$1 AND status='draft' AND NOT EXISTS (SELECT 1 FROM work_enrichment_jobs WHERE work_id=$1 AND state<>'succeeded')`, job.WorkID); err != nil {
		return fmt.Errorf("postgres: publish enriched daily work: %w", err)
	}
	if published+1 == target {
		if _, err = tx.Exec(ctx, `UPDATE ingestion_batches SET state='ready',completed_at=COALESCE(completed_at,now()) WHERE id=$1`, batchID); err != nil {
			return fmt.Errorf("postgres: finish daily batch at publication cap: %w", err)
		}
		if err = discardQueuedDailyCandidates(ctx, tx, batchID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// discardQueuedDailyCandidates is called while the batch row is locked at the
// exact publication boundary. This prevents a scheduler polling delay from
// allowing a completed batch to keep consuming queued candidates.
func discardQueuedDailyCandidates(ctx context.Context, tx pgx.Tx, batchID string) error {
	rows, err := tx.Query(ctx, `SELECT job.id,job.source_item_id,job.attempt_count
		FROM ingestion_jobs job JOIN daily_batch_items item ON item.source_item_id=job.source_item_id
		WHERE item.batch_id=$1 AND job.state='queued' FOR UPDATE OF job`, batchID)
	if err != nil {
		return fmt.Errorf("postgres: list queued daily candidates at cap: %w", err)
	}
	type pending struct {
		jobID, sourceID string
		attempts        int
	}
	items := make([]pending, 0)
	for rows.Next() {
		var item pending
		if err := rows.Scan(&item.jobID, &item.sourceID, &item.attempts); err != nil {
			return fmt.Errorf("postgres: scan queued daily candidate at cap: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("postgres: iterate queued daily candidates at cap: %w", err)
	}
	rows.Close()
	for _, item := range items {
		if _, err := tx.Exec(ctx, `INSERT INTO rejection_records (source_item_id,reason_code,attempt_count) VALUES ($1,$2,$3)`, item.sourceID, ingestion.RejectionDailyTargetReached, item.attempts); err != nil {
			return fmt.Errorf("postgres: record daily cap rejection: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE ingestion_jobs SET state='rejected',lease_owner=NULL,lease_until=NULL WHERE id=$1`, item.jobID); err != nil {
			return fmt.Errorf("postgres: reject queued daily candidate at cap: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE source_items SET state='rejected' WHERE id=$1`, item.sourceID); err != nil {
			return fmt.Errorf("postgres: reject queued daily source at cap: %w", err)
		}
	}
	return nil
}

func (r *EnrichmentRepository) Retry(ctx context.Context, job enrichment.Job, cause error) error {
	state := "queued"
	if job.AttemptCount >= 5 {
		state = "failed"
	}
	_, err := r.pool.Exec(ctx, `UPDATE work_enrichment_jobs SET state=$3,next_attempt_at=CASE WHEN $3='queued' THEN now()+($4::text || ' minutes')::interval ELSE now() END,lease_owner=NULL,lease_until=NULL,last_error=$5,updated_at=now() WHERE work_id=$1 AND skill=$2 AND state='claimed'`, job.WorkID, job.Skill, state, job.AttemptCount*5, cause.Error())
	if err != nil {
		return fmt.Errorf("postgres: retry enrichment: %w", err)
	}
	return nil
}

// SucceedAdmissionScore releases the interpretation job only after the
// one-pass pre-ingestion result has been written to work_analyses.
func (r *EnrichmentRepository) SucceedAdmissionScore(ctx context.Context, workID string) error {
	command, err := r.pool.Exec(ctx, `UPDATE work_enrichment_jobs SET state='succeeded',lease_owner=NULL,lease_until=NULL,last_error='',updated_at=now() WHERE work_id=$1 AND skill='aesthetic-scoring' AND state='claimed' AND lease_owner='admission'`, workID)
	if err != nil {
		return fmt.Errorf("postgres: complete admission scoring: %w", err)
	}
	if command.RowsAffected() != 1 {
		return fmt.Errorf("postgres: admission scoring transition rejected")
	}
	return nil
}

// RetryAdmissionScore makes the ordinary scoring job claimable when saving a
// one-pass result failed after the work was safely created.
func (r *EnrichmentRepository) RetryAdmissionScore(ctx context.Context, workID string) error {
	command, err := r.pool.Exec(ctx, `UPDATE work_enrichment_jobs SET state='queued',lease_owner=NULL,lease_until=NULL,next_attempt_at=now(),updated_at=now() WHERE work_id=$1 AND skill='aesthetic-scoring' AND state='claimed' AND lease_owner='admission'`, workID)
	if err != nil {
		return fmt.Errorf("postgres: retry admission scoring: %w", err)
	}
	if command.RowsAffected() != 1 {
		return fmt.Errorf("postgres: admission scoring retry transition rejected")
	}
	return nil
}

var _ enrichment.Repository = (*EnrichmentRepository)(nil)
