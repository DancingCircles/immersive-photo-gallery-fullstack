package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// IngestionRepository owns source identity, lease claiming and terminal job state.
type IngestionRepository struct{ pool *pgxpool.Pool }

func NewIngestionRepository(pool *pgxpool.Pool) *IngestionRepository {
	return &IngestionRepository{pool: pool}
}

func (r *IngestionRepository) UpsertSource(ctx context.Context, source ingestion.SourceRecord) (ingestion.SourceRecord, error) {
	const q = `INSERT INTO source_items (provider, external_id, source_url, media_url, creator_name, license_name, license_url, license_snapshot)
	VALUES ($1,$2,$3,$4,$5,$6,$7,$8::jsonb)
	ON CONFLICT (provider, external_id) DO UPDATE SET source_url=EXCLUDED.source_url, media_url=EXCLUDED.media_url, creator_name=EXCLUDED.creator_name, license_name=EXCLUDED.license_name, license_url=EXCLUDED.license_url, license_snapshot=EXCLUDED.license_snapshot
	RETURNING id, provider, external_id, source_url, media_url, creator_name, license_name, license_url, created_at`
	if source.LicenseSnapshot == "" {
		source.LicenseSnapshot = "{}"
	}
	err := r.pool.QueryRow(ctx, q, source.Provider, source.ExternalID, source.SourceURL, source.MediaURL, source.CreatorName, source.LicenseName, source.LicenseURL, source.LicenseSnapshot).Scan(&source.ID, &source.Provider, &source.ExternalID, &source.SourceURL, &source.MediaURL, &source.CreatorName, &source.LicenseName, &source.LicenseURL, &source.RetrievedAt)
	if err != nil {
		return ingestion.SourceRecord{}, fmt.Errorf("postgres: upsert source: %w", err)
	}
	return source, nil
}

func (r *IngestionRepository) Enqueue(ctx context.Context, sourceID string) (ingestion.Job, error) {
	const q = `INSERT INTO ingestion_jobs (source_item_id) VALUES ($1) ON CONFLICT (source_item_id) DO UPDATE SET source_item_id=EXCLUDED.source_item_id
	RETURNING id, source_item_id, state, attempt_count, next_attempt_at, COALESCE(lease_owner,''), COALESCE(lease_until,'epoch'::timestamptz)`
	return scanJob(r.pool.QueryRow(ctx, q, sourceID))
}

// HasExactSHA256 reports whether an accepted asset already owns the content hash.
func (r *IngestionRepository) HasExactSHA256(ctx context.Context, sha256 string) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM work_assets WHERE sha256 = $1)`, sha256).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("postgres: exact hash lookup: %w", err)
	}
	return exists, nil
}

func (r *IngestionRepository) Claim(ctx context.Context, owner string, lease time.Duration) (ingestion.Job, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return ingestion.Job{}, fmt.Errorf("postgres: begin claim: %w", err)
	}
	defer tx.Rollback(ctx)
	const q = `WITH candidate AS (SELECT id FROM ingestion_jobs WHERE (state='queued' AND next_attempt_at <= now()) OR (state='claimed' AND lease_until < now()) ORDER BY next_attempt_at,id FOR UPDATE SKIP LOCKED LIMIT 1)
	UPDATE ingestion_jobs j SET state='claimed', attempt_count=j.attempt_count+1, lease_owner=$1, lease_until=now()+$2::interval FROM candidate WHERE j.id=candidate.id
	RETURNING j.id,j.source_item_id,j.state,j.attempt_count,j.next_attempt_at,COALESCE(j.lease_owner,''),COALESCE(j.lease_until,'epoch'::timestamptz)`
	job, err := scanJob(tx.QueryRow(ctx, q, owner, lease.String()))
	if errors.Is(err, pgx.ErrNoRows) {
		return ingestion.Job{}, ingestion.ErrNoJob
	}
	if err != nil {
		return ingestion.Job{}, fmt.Errorf("postgres: claim: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return ingestion.Job{}, fmt.Errorf("postgres: commit claim: %w", err)
	}
	return job, nil
}

func (r *IngestionRepository) Complete(ctx context.Context, result ingestion.JobResult) error {
	_, err := r.pool.Exec(ctx, `UPDATE ingestion_jobs SET state='completed',lease_owner=NULL,lease_until=NULL WHERE id=$1 AND state='claimed'`, result.Job.ID)
	if err != nil {
		return fmt.Errorf("postgres: complete: %w", err)
	}
	return nil
}
func (r *IngestionRepository) Retry(ctx context.Context, job ingestion.Job, cause error) error {
	_, err := r.pool.Exec(ctx, `UPDATE ingestion_jobs SET state=$2,next_attempt_at=COALESCE(NULLIF($3,'epoch'::timestamptz),now()),lease_owner=NULL,lease_until=NULL WHERE id=$1`, job.ID, job.State, job.NextAttemptAt)
	if err != nil {
		return fmt.Errorf("postgres: retry: %w", err)
	}
	return nil
}
func (r *IngestionRepository) Reject(ctx context.Context, rejection ingestion.Rejection) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var sourceID string
	if err = tx.QueryRow(ctx, `SELECT source_item_id FROM ingestion_jobs WHERE id=$1 FOR UPDATE`, rejection.JobID).Scan(&sourceID); err != nil {
		return fmt.Errorf("postgres: rejection job: %w", err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO rejection_records (source_item_id,reason_code,attempt_count) VALUES ($1,$2,$3)`, sourceID, rejection.ReasonCode, rejection.AttemptCount); err != nil {
		return fmt.Errorf("postgres: rejection record: %w", err)
	}
	if _, err = tx.Exec(ctx, `UPDATE ingestion_jobs SET state='rejected',lease_owner=NULL,lease_until=NULL WHERE id=$1`, rejection.JobID); err != nil {
		return fmt.Errorf("postgres: reject job: %w", err)
	}
	return tx.Commit(ctx)
}

type row interface{ Scan(...any) error }

func scanJob(row row) (ingestion.Job, error) {
	var j ingestion.Job
	err := row.Scan(&j.ID, &j.SourceID, &j.State, &j.AttemptCount, &j.NextAttemptAt, &j.LeaseOwner, &j.LeaseUntil)
	return j, err
}
