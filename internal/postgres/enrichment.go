package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/enrichment"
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
	_, err = tx.Exec(ctx, `UPDATE works SET status='published',published_at=COALESCE(published_at,now()),updated_at=now()
		WHERE id=$1 AND status='draft' AND NOT EXISTS (SELECT 1 FROM work_enrichment_jobs WHERE work_id=$1 AND state<>'succeeded')`, job.WorkID)
	if err != nil {
		return fmt.Errorf("postgres: publish enriched work: %w", err)
	}
	return tx.Commit(ctx)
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
