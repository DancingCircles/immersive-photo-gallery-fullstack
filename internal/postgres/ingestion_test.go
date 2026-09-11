package postgres_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/postgres"
	"github.com/DancingCircles/immersive-photo-gallery-api/migrations"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestIngestionMigrationSchema(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}

	ctx := context.Background()
	pool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(pool.Close)
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatalf("Migrate() error = %v", err)
	}

	for _, table := range []string{"source_items", "ingestion_jobs", "rejection_records"} {
		var exists bool
		if err := pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", "public."+table).Scan(&exists); err != nil {
			t.Fatalf("query table %q: %v", table, err)
		}
		if !exists {
			t.Errorf("table %q does not exist", table)
		}
	}

	assertUniqueIndex(t, ctx, pool, "source_items", "provider, external_id")
	assertUniqueIndex(t, ctx, pool, "work_assets", "sha256")

	var definition string
	if err := pool.QueryRow(ctx, `
		SELECT pg_get_indexdef(indexrelid)
		FROM pg_index
		WHERE indexrelid = 'ingestion_jobs_claimable_idx'::regclass`).Scan(&definition); err != nil {
		t.Fatalf("query claimable-job index: %v", err)
	}
	if !strings.Contains(definition, "WHERE (state = 'queued'::text)") || !strings.Contains(definition, "next_attempt_at") {
		t.Errorf("claimable-job index = %q, want partial queued index ordered by next_attempt_at", definition)
	}

	var rejectionStateConstraint bool
	if err := pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM pg_constraint
			WHERE conrelid = 'rejection_records'::regclass
			  AND contype = 'c'
			  AND pg_get_constraintdef(oid) LIKE '%state%'
		)`).Scan(&rejectionStateConstraint); err != nil {
		t.Fatalf("query rejection state constraint: %v", err)
	}
	if !rejectionStateConstraint {
		t.Error("rejection_records must constrain rejection state")
	}

	var rejectionSourceForeignKey bool
	if err := pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM pg_constraint
			WHERE conrelid = 'rejection_records'::regclass
			  AND contype = 'f'
			  AND confrelid = 'source_items'::regclass
		)`).Scan(&rejectionSourceForeignKey); err != nil {
		t.Fatalf("query rejection source foreign key: %v", err)
	}
	if !rejectionSourceForeignKey {
		t.Error("rejection_records must reference source_items")
	}

	for _, column := range []string{"source_item_id", "object_key", "sha256", "perceptual_hash", "byte_size", "processing_version"} {
		assertColumn(t, ctx, pool, "work_assets", column)
	}
	for _, column := range []string{"title", "description"} {
		assertColumn(t, ctx, pool, "source_items", column)
	}
}

func TestIngestionRepositoryUpsertsEnqueuesClaimsAndRejects(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "TRUNCATE rejection_records, ingestion_jobs, source_items CASCADE"); err != nil {
		t.Fatal(err)
	}
	repository := postgres.NewIngestionRepository(pool)
	source := ingestion.SourceRecord{Provider: "test", ExternalID: "source-1", Title: "Complete source title", Description: "Complete source description", SourceURL: "https://example.test/source", MediaURL: "https://example.test/image.jpg", CreatorName: "Creator", LicenseName: "CC BY", LicenseURL: "https://creativecommons.org/licenses/by/4.0/"}
	first, err := repository.UpsertSource(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	second, err := repository.UpsertSource(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID {
		t.Fatalf("upsert IDs = %q, %q", first.ID, second.ID)
	}
	job, err := repository.Enqueue(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	again, err := repository.Enqueue(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.ID != again.ID {
		t.Fatalf("enqueue IDs = %q, %q", job.ID, again.ID)
	}
	claimed, err := repository.Claim(ctx, "test-worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if claimed.ID != job.ID || claimed.State != ingestion.Claimed || claimed.AttemptCount != 1 {
		t.Fatalf("claimed = %+v", claimed)
	}
	if claimed.Source.Provider != source.Provider || claimed.Source.ExternalID != source.ExternalID || claimed.Source.Title != source.Title || claimed.Source.Description != source.Description || claimed.Source.SourceURL != source.SourceURL || claimed.Source.MediaURL != source.MediaURL || claimed.Source.CreatorName != source.CreatorName || claimed.Source.LicenseName != source.LicenseName || claimed.Source.LicenseURL != source.LicenseURL {
		t.Fatalf("claimed source = %+v, want persisted source %+v", claimed.Source, source)
	}
	if err := repository.Reject(ctx, ingestion.Rejection{JobID: claimed.ID, SourceID: claimed.SourceID, State: ingestion.Rejected, ReasonCode: "TEST", AttemptCount: claimed.AttemptCount}); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM rejection_records WHERE source_item_id=$1", first.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("rejections=%d", count)
	}
}

func TestIngestionRepositoryRecoversExpiredLeaseAndPersistsRetry(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "TRUNCATE rejection_records, ingestion_jobs, source_items CASCADE"); err != nil {
		t.Fatal(err)
	}
	r := postgres.NewIngestionRepository(pool)
	s, err := r.UpsertSource(ctx, ingestion.SourceRecord{Provider: "test", ExternalID: "expired", SourceURL: "https://example.test/s", MediaURL: "https://example.test/i", CreatorName: "C", LicenseName: "CC BY", LicenseURL: "https://example.test/l"})
	if err != nil {
		t.Fatal(err)
	}
	j, err := r.Enqueue(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE ingestion_jobs SET state='claimed', lease_until=now()-interval '1 minute' WHERE id=$1", j.ID); err != nil {
		t.Fatal(err)
	}
	claimed, err := r.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if claimed.AttemptCount != 1 || claimed.LeaseOwner != "worker" {
		t.Fatalf("claimed=%+v", claimed)
	}
	next := time.Now().Add(5 * time.Minute).UTC()
	claimed.State = ingestion.Queued
	claimed.NextAttemptAt = next
	if err := r.Retry(ctx, claimed, fmt.Errorf("temporary")); err != nil {
		t.Fatal(err)
	}
	var state string
	var at time.Time
	if err := pool.QueryRow(ctx, "SELECT state,next_attempt_at FROM ingestion_jobs WHERE id=$1", j.ID).Scan(&state, &at); err != nil {
		t.Fatal(err)
	}
	if state != "queued" || at.Before(next.Add(-time.Second)) {
		t.Fatalf("retry state=%s at=%s", state, at)
	}
}

func TestIngestionRepositoryCompletesJobWithDraftWorkAndAssets(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	r := postgres.NewIngestionRepository(pool)
	source, err := r.UpsertSource(ctx, ingestion.SourceRecord{Provider: "completion", ExternalID: fmt.Sprintf("source-%d", time.Now().UnixNano()), Title: "A complete title", Description: "A complete source description", SourceURL: "https://example.test/source", MediaURL: "https://example.test/image.jpg", CreatorName: "Creator", LicenseName: "CC BY", LicenseURL: "https://creativecommons.org/licenses/by/4.0/"})
	if err != nil {
		t.Fatal(err)
	}
	job, err := r.Enqueue(ctx, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := r.Claim(ctx, "completion-worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	workID := uuid.NewString()
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "DELETE FROM work_analyses WHERE work_id=$1", workID)
		_, _ = pool.Exec(ctx, "DELETE FROM work_assets WHERE work_id=$1", workID)
		_, _ = pool.Exec(ctx, "DELETE FROM work_attributions WHERE work_id=$1", workID)
		_, _ = pool.Exec(ctx, "DELETE FROM works WHERE id=$1", workID)
		_, _ = pool.Exec(ctx, "DELETE FROM ingestion_jobs WHERE id=$1", job.ID)
		_, _ = pool.Exec(ctx, "DELETE FROM source_items WHERE id=$1", source.ID)
	})
	result := ingestion.JobResult{Job: claimed, Source: claimed.Source, WorkID: workID, Media: ingestion.ProcessedMedia{Objects: []ingestion.MediaObject{
		{Kind: "original", ObjectKey: "originals/work/source.jpg", Format: "jpg", Width: 640, Height: 400, ByteSize: 12, SHA256: "complete-" + workID, PerceptualHash: "abc", ProcessingVersion: "v1"},
		{Kind: "thumbnail", ObjectKey: "derivatives/work/thumb.webp", Format: "webp", Width: 480, Height: 300, ByteSize: 10, ProcessingVersion: "v1"},
		{Kind: "display", ObjectKey: "derivatives/work/display.webp", Format: "webp", Width: 640, Height: 400, ByteSize: 11, ProcessingVersion: "v1"},
	}}}
	if err := r.Complete(ctx, result); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	var jobState, sourceState, title, description string
	var assetCount, attributionCount int
	var qualityScore float64
	var rubricVersion string
	if err := pool.QueryRow(ctx, "SELECT state FROM ingestion_jobs WHERE id=$1", job.ID).Scan(&jobState); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT state FROM source_items WHERE id=$1", source.ID).Scan(&sourceState); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT title,description FROM works WHERE id=$1", workID).Scan(&title, &description); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM work_assets WHERE work_id=$1", workID).Scan(&assetCount); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM work_attributions WHERE work_id=$1", workID).Scan(&attributionCount); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT quality_score,rubric_version FROM work_analyses WHERE work_id=$1", workID).Scan(&qualityScore, &rubricVersion); err != nil {
		t.Fatal(err)
	}
	if jobState != "completed" || sourceState != "completed" || title != source.Title || description != source.Description || assetCount != 3 || attributionCount != 1 || qualityScore != 0 || rubricVersion != "analysis-disabled-v1" {
		t.Fatalf("completion state job=%q source=%q assets=%d attribution=%d", jobState, sourceState, assetCount, attributionCount)
	}
}

func TestIngestionRepositoryConcurrentClaimersReceiveDifferentJobs(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "TRUNCATE rejection_records, ingestion_jobs, source_items CASCADE"); err != nil {
		t.Fatal(err)
	}
	r := postgres.NewIngestionRepository(pool)
	for _, id := range []string{"one", "two"} {
		s, err := r.UpsertSource(ctx, ingestion.SourceRecord{Provider: "concurrent", ExternalID: id, SourceURL: "https://example.test/" + id, MediaURL: "https://example.test/" + id + ".jpg", CreatorName: "C", LicenseName: "CC BY", LicenseURL: "https://example.test/license"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.Enqueue(ctx, s.ID); err != nil {
			t.Fatal(err)
		}
	}
	jobs := make(chan ingestion.Job, 2)
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for _, owner := range []string{"worker-a", "worker-b"} {
		wg.Add(1)
		go func(owner string) {
			defer wg.Done()
			j, e := r.Claim(ctx, owner, time.Minute)
			if e != nil {
				errs <- e
				return
			}
			jobs <- j
		}(owner)
	}
	wg.Wait()
	close(jobs)
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
	seen := map[string]bool{}
	for j := range jobs {
		seen[j.ID] = true
	}
	if len(seen) != 2 {
		t.Fatalf("claimed %d unique jobs, want 2", len(seen))
	}
}

func TestIngestionRepositoryFindsExactAssetHash(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	publicID := fmt.Sprintf("hash-%d", time.Now().UnixNano())
	sha := fmt.Sprintf("known-sha-%d", time.Now().UnixNano())
	var workID string
	if err := pool.QueryRow(ctx, `INSERT INTO works (public_id,title,photographer_name) VALUES ($1,'hash','creator') RETURNING id`, publicID).Scan(&workID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO work_assets (work_id,kind,url,width,height,format,sha256,perceptual_hash) VALUES ($1,'original','https://example.test/o',1,1,'jpg',$2,'abcdef')`, workID, sha); err != nil {
		t.Fatal(err)
	}
	r := postgres.NewIngestionRepository(pool)
	found, err := r.HasExactSHA256(ctx, sha)
	if err != nil || !found {
		t.Fatalf("known hash = %v,%v", found, err)
	}
	found, err = r.HasExactSHA256(ctx, "missing")
	if err != nil || found {
		t.Fatalf("missing hash = %v,%v", found, err)
	}
	hashes, err := r.PerceptualHashes(ctx)
	if err != nil {
		t.Fatalf("PerceptualHashes: %v", err)
	}
	foundHash := false
	for _, hash := range hashes {
		foundHash = foundHash || hash == "abcdef"
	}
	if !foundHash {
		t.Fatalf("perceptual hashes = %v, want abcdef", hashes)
	}
}

func TestIngestionMigrationPreservesV1Content(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}

	ctx := context.Background()
	pool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(pool.Close)

	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("Acquire() error = %v", err)
	}
	t.Cleanup(conn.Release)
	for _, extension := range []string{"uuid-ossp", "pg_trgm"} {
		if _, err := conn.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS "`+extension+`" WITH SCHEMA public`); err != nil {
			t.Fatalf("create extension %q: %v", extension, err)
		}
	}

	schema := fmt.Sprintf("ingestion_v1_compat_%d", time.Now().UnixNano())
	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create isolated schema: %v", err)
	}
	t.Cleanup(func() {
		if _, err := conn.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Errorf("drop isolated schema: %v", err)
		}
	})
	if _, err := conn.Exec(ctx, "SET search_path TO "+schema+", public"); err != nil {
		t.Fatalf("set isolated search path: %v", err)
	}

	v1, err := migrations.Files.ReadFile("00001_foundation.sql")
	if err != nil {
		t.Fatalf("read V1 migration: %v", err)
	}
	v1SQL := string(v1)
	for _, extension := range []string{"pg_trgm", "vector", "uuid-ossp"} {
		v1SQL = strings.Replace(v1SQL, `CREATE EXTENSION IF NOT EXISTS "`+extension+`";`, "", 1)
	}
	if _, err := conn.Exec(ctx, v1SQL); err != nil {
		t.Fatalf("apply V1 migration: %v", err)
	}

	var workID string
	if err := conn.QueryRow(ctx, `
		INSERT INTO works (public_id, title, photographer_name)
		VALUES ('v1-public-work', 'V1 title', 'V1 photographer')
		RETURNING id`).Scan(&workID); err != nil {
		t.Fatalf("insert V1 work: %v", err)
	}
	if _, err := conn.Exec(ctx, `
		INSERT INTO work_assets (work_id, kind, url, width, height, format)
		VALUES ($1, 'display', 'https://example.test/v1.webp', 1600, 1200, 'webp')`, workID); err != nil {
		t.Fatalf("insert V1 work asset: %v", err)
	}

	v2, err := migrations.Files.ReadFile("00002_ingestion.sql")
	if err != nil {
		t.Fatalf("read V2 migration: %v", err)
	}
	if _, err := conn.Exec(ctx, string(v2)); err != nil {
		t.Fatalf("apply V2 migration: %v", err)
	}

	var title, assetURL string
	if err := conn.QueryRow(ctx, `
		SELECT w.title, a.url
		FROM works w
		JOIN work_assets a ON a.work_id = w.id
		WHERE w.public_id = 'v1-public-work' AND a.kind = 'display'`).Scan(&title, &assetURL); err != nil {
		t.Fatalf("query V1 content after V2 migration: %v", err)
	}
	if title != "V1 title" || assetURL != "https://example.test/v1.webp" {
		t.Errorf("V1 content after V2 migration = (%q, %q), want preserved work and asset", title, assetURL)
	}
}

func assertUniqueIndex(t *testing.T, ctx context.Context, pool *pgxpool.Pool, table, columns string) {
	t.Helper()
	var exists bool
	if err := pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM pg_index i
			JOIN pg_class c ON c.oid = i.indexrelid
			WHERE i.indrelid = $1::regclass
			  AND i.indisunique
			  AND replace(pg_get_indexdef(i.indexrelid), ' ', '') LIKE '%' || replace($2, ' ', '') || '%'
		)`, table, columns).Scan(&exists); err != nil {
		t.Fatalf("query unique index for %s (%s): %v", table, columns, err)
	}
	if !exists {
		t.Errorf("%s must have a unique index on (%s)", table, columns)
	}
}

func assertColumn(t *testing.T, ctx context.Context, pool *pgxpool.Pool, table, column string) {
	t.Helper()
	var exists bool
	if err := pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2
		)`, table, column).Scan(&exists); err != nil {
		t.Fatalf("query column %s.%s: %v", table, column, err)
	}
	if !exists {
		t.Errorf("column %s.%s does not exist", table, column)
	}
}
