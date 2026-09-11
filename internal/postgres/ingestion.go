package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// IngestionRepository owns source identity, lease claiming and terminal job state.
type IngestionRepository struct{ pool *pgxpool.Pool }

type RejectionRecord struct {
	SourceID     string
	ReasonCode   string
	AttemptCount int
	CreatedAt    time.Time
}

func NewIngestionRepository(pool *pgxpool.Pool) *IngestionRepository {
	return &IngestionRepository{pool: pool}
}

// Pool is exposed for the private owner command, which composes the daily
// batch repository with the existing ingestion repository in one process.
func (r *IngestionRepository) Pool() *pgxpool.Pool { return r.pool }

func (r *IngestionRepository) UpsertSource(ctx context.Context, source ingestion.SourceRecord) (ingestion.SourceRecord, error) {
	const q = `INSERT INTO source_items (provider, external_id, title, description, source_url, media_url, creator_name, license_name, license_url, license_snapshot)
	VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb)
	ON CONFLICT (provider, external_id) DO UPDATE SET title=EXCLUDED.title, description=EXCLUDED.description, source_url=EXCLUDED.source_url, media_url=EXCLUDED.media_url, creator_name=EXCLUDED.creator_name, license_name=EXCLUDED.license_name, license_url=EXCLUDED.license_url, license_snapshot=EXCLUDED.license_snapshot
	RETURNING id, provider, external_id, title, description, source_url, media_url, creator_name, license_name, license_url, created_at`
	if source.LicenseSnapshot == "" {
		source.LicenseSnapshot = "{}"
	}
	err := r.pool.QueryRow(ctx, q, source.Provider, source.ExternalID, source.Title, source.Description, source.SourceURL, source.MediaURL, source.CreatorName, source.LicenseName, source.LicenseURL, source.LicenseSnapshot).Scan(&source.ID, &source.Provider, &source.ExternalID, &source.Title, &source.Description, &source.SourceURL, &source.MediaURL, &source.CreatorName, &source.LicenseName, &source.LicenseURL, &source.RetrievedAt)
	if err != nil {
		return ingestion.SourceRecord{}, fmt.Errorf("postgres: upsert source: %w", err)
	}
	if source.Title != "" || source.Description != "" {
		if _, err := r.pool.Exec(ctx, `UPDATE works AS work SET
			title=CASE WHEN $2 <> '' THEN $2 ELSE work.title END,
			description=CASE WHEN $3 <> '' THEN $3 ELSE work.description END,
			updated_at=now()
			WHERE work.id IN (SELECT asset.work_id FROM work_assets AS asset WHERE asset.source_item_id=$1)`, source.ID, source.Title, source.Description); err != nil {
			return ingestion.SourceRecord{}, fmt.Errorf("postgres: refresh sourced work text: %w", err)
		}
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

// PerceptualHashes returns accepted original-image hashes for the V2 near-
// duplicate check. The comparison itself stays in the ingestion domain.
func (r *IngestionRepository) PerceptualHashes(ctx context.Context) ([]string, error) {
	rows, err := r.pool.Query(ctx, `SELECT perceptual_hash FROM work_assets WHERE kind='original' AND perceptual_hash IS NOT NULL`)
	if err != nil {
		return nil, fmt.Errorf("postgres: perceptual hash lookup: %w", err)
	}
	defer rows.Close()
	hashes := make([]string, 0)
	for rows.Next() {
		var hash string
		if err := rows.Scan(&hash); err != nil {
			return nil, fmt.Errorf("postgres: scan perceptual hash: %w", err)
		}
		hashes = append(hashes, hash)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres: iterate perceptual hashes: %w", err)
	}
	return hashes, nil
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
	const sourceQuery = `SELECT id,provider,external_id,title,description,source_url,media_url,creator_name,license_name,license_url,license_snapshot::text,created_at FROM source_items WHERE id=$1`
	if err := tx.QueryRow(ctx, sourceQuery, job.SourceID).Scan(
		&job.Source.ID,
		&job.Source.Provider,
		&job.Source.ExternalID,
		&job.Source.Title,
		&job.Source.Description,
		&job.Source.SourceURL,
		&job.Source.MediaURL,
		&job.Source.CreatorName,
		&job.Source.LicenseName,
		&job.Source.LicenseURL,
		&job.Source.LicenseSnapshot,
		&job.Source.RetrievedAt,
	); err != nil {
		return ingestion.Job{}, fmt.Errorf("postgres: claim source: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return ingestion.Job{}, fmt.Errorf("postgres: commit claim: %w", err)
	}
	return job, nil
}

func (r *IngestionRepository) Complete(ctx context.Context, result ingestion.JobResult) error {
	if result.WorkID == "" || len(result.Media.Objects) != 3 {
		return fmt.Errorf("postgres: incomplete completion result")
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: begin complete: %w", err)
	}
	defer tx.Rollback(ctx)

	var sourceID string
	err = tx.QueryRow(ctx, `SELECT source_item_id FROM ingestion_jobs WHERE id=$1 AND state='claimed' FOR UPDATE`, result.Job.ID).Scan(&sourceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ingestion.ErrInvalidTransition
	}
	if err != nil {
		return fmt.Errorf("postgres: complete job: %w", err)
	}
	if sourceID != result.Source.ID || sourceID != result.Job.SourceID {
		return fmt.Errorf("postgres: completion source does not match claimed job")
	}

	title := strings.TrimSpace(result.Source.Title)
	if title == "" {
		title = strings.TrimSpace(result.Source.ExternalID)
	}
	if title == "" {
		title = "Imported work"
	}
	publicID := "work-" + result.WorkID
	var batchID *string
	if err = tx.QueryRow(ctx, `SELECT batch_id FROM daily_batch_items WHERE source_item_id=$1 ORDER BY created_at DESC LIMIT 1`, sourceID).Scan(&batchID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("postgres: find daily batch: %w", err)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		batchID = nil
		err = nil
	}
	if _, err = tx.Exec(ctx, `INSERT INTO works (id,public_id,status,title,description,photographer_name,ingestion_batch_id) VALUES ($1,$2,'draft',$3,$4,$5,$6)`, result.WorkID, publicID, title, strings.TrimSpace(result.Source.Description), result.Source.CreatorName, batchID); err != nil {
		return fmt.Errorf("postgres: create work: %w", err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO work_attributions (work_id,creator_name,creator_url,source_url,license_name,license_url,license_snapshot) VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb)`, result.WorkID, result.Source.CreatorName, result.Source.CreatorURL, result.Source.SourceURL, result.Source.LicenseName, result.Source.LicenseURL, defaultJSON(result.Source.LicenseSnapshot)); err != nil {
		return fmt.Errorf("postgres: create attribution: %w", err)
	}
	for _, object := range result.Media.Objects {
		if _, err = tx.Exec(ctx, `INSERT INTO work_assets (work_id,kind,url,width,height,format,source_item_id,object_key,sha256,perceptual_hash,byte_size,processing_version) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, result.WorkID, object.Kind, object.ObjectKey, object.Width, object.Height, object.Format, sourceID, object.ObjectKey, nullableString(object.SHA256), nullableString(object.PerceptualHash), object.ByteSize, object.ProcessingVersion); err != nil {
			return fmt.Errorf("postgres: create %s asset: %w", object.Kind, err)
		}
	}
	if _, err = tx.Exec(ctx, `INSERT INTO work_analyses (work_id,quality_score,confidence,rubric_version,provider) VALUES ($1,0,0,'analysis-disabled-v1','none')`, result.WorkID); err != nil {
		return fmt.Errorf("postgres: create baseline analysis: %w", err)
	}
	if result.AdmissionScoringPending {
		if _, err = tx.Exec(ctx, `INSERT INTO work_enrichment_jobs (work_id,skill,state,lease_owner,lease_until) VALUES ($1,'aesthetic-scoring','claimed','admission',now()+interval '5 minutes'),($1,'ai-interpretation','queued',NULL,NULL)`, result.WorkID); err != nil {
			return fmt.Errorf("postgres: reserve admission scoring: %w", err)
		}
	} else if _, err = tx.Exec(ctx, `INSERT INTO work_enrichment_jobs (work_id,skill) VALUES ($1,'aesthetic-scoring'),($1,'ai-interpretation')`, result.WorkID); err != nil {
		return fmt.Errorf("postgres: enqueue enrichment skills: %w", err)
	}
	if _, err = tx.Exec(ctx, `UPDATE source_items SET state='completed' WHERE id=$1`, sourceID); err != nil {
		return fmt.Errorf("postgres: complete source: %w", err)
	}
	if _, err = tx.Exec(ctx, `UPDATE ingestion_jobs SET state='completed',lease_owner=NULL,lease_until=NULL WHERE id=$1`, result.Job.ID); err != nil {
		return fmt.Errorf("postgres: complete job: %w", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: commit complete: %w", err)
	}
	return nil
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func defaultJSON(value string) string {
	if strings.TrimSpace(value) == "" {
		return "{}"
	}
	return value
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
	if _, err = tx.Exec(ctx, `UPDATE source_items SET state='rejected' WHERE id=$1`, sourceID); err != nil {
		return fmt.Errorf("postgres: reject source: %w", err)
	}
	return tx.Commit(ctx)
}

// CurationCandidate is an already-published work that can be re-evaluated by
// the current exhibition gate without exposing object-store details publicly.
type CurationCandidate struct {
	PublicID, ObjectKey, ContentType string
}

func (r *IngestionRepository) ListPublishedCurationCandidates(ctx context.Context, limit int) ([]CurationCandidate, error) {
	if limit < 1 || limit > 1000 {
		return nil, fmt.Errorf("postgres: curation limit must be between 1 and 1000")
	}
	rows, err := r.pool.Query(ctx, `SELECT work.public_id,asset.object_key,
		CASE WHEN asset.format='jpg' THEN 'image/jpeg' ELSE 'image/' || asset.format END
		FROM works work JOIN work_assets asset ON asset.work_id=work.id AND asset.kind='original'
		WHERE work.status='published' ORDER BY work.published_at DESC,work.public_id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("postgres: list published curation candidates: %w", err)
	}
	defer rows.Close()
	candidates := make([]CurationCandidate, 0, limit)
	for rows.Next() {
		var candidate CurationCandidate
		if err := rows.Scan(&candidate.PublicID, &candidate.ObjectKey, &candidate.ContentType); err != nil {
			return nil, fmt.Errorf("postgres: scan curation candidate: %w", err)
		}
		candidates = append(candidates, candidate)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres: iterate curation candidates: %w", err)
	}
	return candidates, nil
}

// PurgeCurationRejectedWork removes a rejected work and all three of its media
// objects from the gallery's persistence graph. The source record remains as a
// rejected audit trail, preventing the same provider item from being queued
// again.
func (r *IngestionRepository) PurgeCurationRejectedWork(ctx context.Context, publicID string) ([]string, error) {
	if strings.TrimSpace(publicID) == "" {
		return nil, fmt.Errorf("postgres: public work id is required")
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("postgres: begin curation purge: %w", err)
	}
	defer tx.Rollback(ctx)
	var workID, sourceID string
	err = tx.QueryRow(ctx, `SELECT work.id,asset.source_item_id FROM works work
		JOIN work_assets asset ON asset.work_id=work.id AND asset.kind='original'
		WHERE work.public_id=$1 AND work.status='published' FOR UPDATE OF work`, publicID).Scan(&workID, &sourceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("postgres: published work not found")
	}
	if err != nil {
		return nil, fmt.Errorf("postgres: find curation purge work: %w", err)
	}
	rows, err := tx.Query(ctx, `SELECT object_key FROM work_assets WHERE work_id=$1 ORDER BY kind`, workID)
	if err != nil {
		return nil, fmt.Errorf("postgres: list curation purge objects: %w", err)
	}
	keys := make([]string, 0, 3)
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			rows.Close()
			return nil, fmt.Errorf("postgres: scan curation purge object: %w", err)
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("postgres: iterate curation purge objects: %w", err)
	}
	rows.Close()
	var attempts int
	if err = tx.QueryRow(ctx, `SELECT attempt_count FROM ingestion_jobs WHERE source_item_id=$1 FOR UPDATE`, sourceID).Scan(&attempts); err != nil {
		return nil, fmt.Errorf("postgres: find curation purge job: %w", err)
	}
	for _, statement := range []string{
		`DELETE FROM recommendation_items WHERE work_id=$1`,
		`DELETE FROM work_tags WHERE work_id=$1`,
		`DELETE FROM work_enrichment_jobs WHERE work_id=$1`,
		`DELETE FROM work_interpretations WHERE work_id=$1`,
		`DELETE FROM work_analysis_failures WHERE work_id=$1`,
		`DELETE FROM work_analyses WHERE work_id=$1`,
		`DELETE FROM work_attributions WHERE work_id=$1`,
		`DELETE FROM work_assets WHERE work_id=$1`,
		`DELETE FROM works WHERE id=$1`,
	} {
		if _, err = tx.Exec(ctx, statement, workID); err != nil {
			return nil, fmt.Errorf("postgres: curation purge: %w", err)
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE source_items SET state='rejected' WHERE id=$1`, sourceID); err != nil {
		return nil, fmt.Errorf("postgres: reject purged source: %w", err)
	}
	if _, err = tx.Exec(ctx, `UPDATE ingestion_jobs SET state='rejected',lease_owner=NULL,lease_until=NULL WHERE source_item_id=$1`, sourceID); err != nil {
		return nil, fmt.Errorf("postgres: reject purged job: %w", err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO rejection_records (source_item_id,reason_code,attempt_count) VALUES ($1,$2,$3)`, sourceID, ingestion.RejectionCurationRejected, attempts); err != nil {
		return nil, fmt.Errorf("postgres: record curation purge: %w", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("postgres: commit curation purge: %w", err)
	}
	return keys, nil
}

// RetryJob requeues a terminally failed job on an explicit owner action.
func (r *IngestionRepository) RetryJob(ctx context.Context, jobID string) error {
	command, err := r.pool.Exec(ctx, `UPDATE ingestion_jobs SET state='queued',attempt_count=0,next_attempt_at=now(),lease_owner=NULL,lease_until=NULL WHERE id=$1 AND state='failed'`, jobID)
	if err != nil {
		return fmt.Errorf("postgres: retry job: %w", err)
	}
	if command.RowsAffected() != 1 {
		return fmt.Errorf("postgres: retry job: only failed jobs can be retried")
	}
	return nil
}

// SetWorkStatus is the explicit owner-controlled publication boundary. Newly
// ingested works stay drafts until this method is called.
func (r *IngestionRepository) SetWorkStatus(ctx context.Context, publicID, status string) error {
	if status != "draft" && status != "published" {
		return fmt.Errorf("postgres: unsupported work status %q", status)
	}
	command, err := r.pool.Exec(ctx, `UPDATE works SET status=$2, published_at=CASE WHEN $2='published' THEN now() ELSE NULL END, updated_at=now()
		WHERE public_id=$1 AND status IN ('draft','published')`, publicID, status)
	if err != nil {
		return fmt.Errorf("postgres: set work status: %w", err)
	}
	if command.RowsAffected() != 1 {
		return fmt.Errorf("postgres: work is not a publishable draft or published work")
	}
	return nil
}

func (r *IngestionRepository) ListRejections(ctx context.Context, limit int) ([]RejectionRecord, error) {
	if limit < 1 || limit > 100 {
		return nil, fmt.Errorf("postgres: rejection limit must be between 1 and 100")
	}
	rows, err := r.pool.Query(ctx, `SELECT source_item_id,reason_code,attempt_count,created_at FROM rejection_records ORDER BY created_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("postgres: list rejections: %w", err)
	}
	defer rows.Close()
	items := make([]RejectionRecord, 0, limit)
	for rows.Next() {
		var item RejectionRecord
		if err := rows.Scan(&item.SourceID, &item.ReasonCode, &item.AttemptCount, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("postgres: scan rejection: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres: iterate rejections: %w", err)
	}
	return items, nil
}

type row interface{ Scan(...any) error }

func scanJob(row row) (ingestion.Job, error) {
	var j ingestion.Job
	err := row.Scan(&j.ID, &j.SourceID, &j.State, &j.AttemptCount, &j.NextAttemptAt, &j.LeaseOwner, &j.LeaseUntil)
	return j, err
}
