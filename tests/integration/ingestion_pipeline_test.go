package integration

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/postgres"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/storage"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/worker"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

func TestIngestionPipeline(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	endpoint := os.Getenv("TEST_MINIO_ENDPOINT")
	bucket := os.Getenv("TEST_MINIO_BUCKET")
	accessKey := os.Getenv("TEST_MINIO_ACCESS_KEY")
	secretKey := os.Getenv("TEST_MINIO_SECRET_KEY")
	if databaseURL == "" || endpoint == "" || bucket == "" || accessKey == "" || secretKey == "" {
		t.Skip("set TEST_DATABASE_URL and TEST_MINIO_* to run the Compose integration test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate PostgreSQL: %v", err)
	}

	objects, err := storage.NewMinIO(endpoint, bucket, accessKey, secretKey, false)
	if err != nil {
		t.Fatalf("create MinIO store: %v", err)
	}
	client, err := minio.New(endpoint, &minio.Options{Creds: credentials.NewStaticV4(accessKey, secretKey, "")})
	if err != nil {
		t.Fatalf("create MinIO verification client: %v", err)
	}
	waitForBucket(t, ctx, client, bucket)

	fixture := fixtureImage(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/licensed-image.png" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(fixture)
	}))
	defer server.Close()

	repository := postgres.NewIngestionRepository(pool)
	externalID := "pipeline-" + uuid.NewString()
	sourceRecord, err := repository.UpsertSource(ctx, ingestion.SourceRecord{
		Provider: "integration", ExternalID: externalID, SourceURL: server.URL + "/source", MediaURL: server.URL + "/licensed-image.png",
		CreatorName: "Integration Test", LicenseName: "CC BY", LicenseURL: "https://creativecommons.org/licenses/by/4.0/", LicenseSnapshot: `{"license":"CC BY"}`,
	})
	if err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	job, err := repository.Enqueue(ctx, sourceRecord.ID)
	if err != nil {
		t.Fatalf("enqueue source: %v", err)
	}
	defer cleanupPipelineData(t, context.Background(), pool, objects, sourceRecord.ID)

	mediaStore, err := ingestion.NewMediaPipelineStore(objects)
	if err != nil {
		t.Fatalf("create media store: %v", err)
	}
	deduplicator, err := ingestion.NewDatabaseDeduplicator(repository, ingestion.DefaultPerceptualDistance)
	if err != nil {
		t.Fatalf("create deduplicator: %v", err)
	}
	policy, err := ingestion.NewRetryPolicy(3)
	if err != nil {
		t.Fatalf("create retry policy: %v", err)
	}
	processor, err := ingestion.NewService(ingestion.ServiceConfig{TempDir: t.TempDir(), RetryPolicy: policy}, ingestion.NewHTTPDownloader(server.Client()), ingestion.MediaInspector{}, deduplicator, mediaStore, repository)
	if err != nil {
		t.Fatalf("create processor: %v", err)
	}
	runContext, stop := context.WithCancel(ctx)
	runner := worker.NewRunner(repository, processor, 1, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	done := make(chan error, 1)
	go func() { done <- runner.Run(runContext) }()

	waitForJobCompletion(t, ctx, pool, job.ID)
	stop()
	if err := <-done; err != context.Canceled {
		t.Fatalf("runner result = %v, want context cancellation", err)
	}

	rows, err := pool.Query(ctx, `SELECT object_key FROM work_assets WHERE source_item_id=$1 ORDER BY kind`, sourceRecord.ID)
	if err != nil {
		t.Fatalf("query persisted assets: %v", err)
	}
	defer rows.Close()
	keys := make([]string, 0, 3)
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			t.Fatalf("scan asset key: %v", err)
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate assets: %v", err)
	}
	if len(keys) != 3 {
		t.Fatalf("persisted asset count = %d, want original, thumbnail and display", len(keys))
	}
	for _, key := range keys {
		info, err := client.StatObject(ctx, bucket, key, minio.StatObjectOptions{})
		if err != nil || info.Size < 1 {
			t.Fatalf("stored object %q: info=%+v error=%v", key, info, err)
		}
	}
}

func TestOwnerImportQueuesFixture(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	endpoint := os.Getenv("TEST_MINIO_ENDPOINT")
	bucket := os.Getenv("TEST_MINIO_BUCKET")
	accessKey := os.Getenv("TEST_MINIO_ACCESS_KEY")
	secretKey := os.Getenv("TEST_MINIO_SECRET_KEY")
	if databaseURL == "" || endpoint == "" || bucket == "" || accessKey == "" || secretKey == "" {
		t.Skip("set TEST_DATABASE_URL and TEST_MINIO_* to run the Compose integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate PostgreSQL: %v", err)
	}
	objects, err := storage.NewMinIO(endpoint, bucket, accessKey, secretKey, false)
	if err != nil {
		t.Fatalf("create MinIO store: %v", err)
	}

	fixturePath := filepath.Join(t.TempDir(), "owner-import.png")
	if err := os.WriteFile(fixturePath, fixtureImage(t), 0o600); err != nil {
		t.Fatalf("write owner fixture: %v", err)
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repository root: %v", err)
	}
	command := exec.CommandContext(ctx, "go", "run", "./cmd/owner", "import",
		"--file", fixturePath,
		"--source-url", "https://example.test/owner-fixture",
		"--license", "CC BY",
		"--license-url", "https://creativecommons.org/licenses/by/4.0/",
		"--creator", "Integration Owner",
	)
	command.Dir = root
	command.Env = append(os.Environ(), "DATABASE_URL="+databaseURL)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("owner import: %v\n%s", err, output)
	}
	sourceID := ownerImportSourceID(t, string(output))
	defer cleanupPipelineData(t, context.Background(), pool, objects, sourceID)

	var provider, sourceURL, licenseName string
	if err := pool.QueryRow(ctx, `SELECT provider,source_url,license_name FROM source_items WHERE id=$1`, sourceID).Scan(&provider, &sourceURL, &licenseName); err != nil {
		t.Fatalf("query owner source: %v", err)
	}
	if provider != "owner" || sourceURL != "https://example.test/owner-fixture" || licenseName != "CC BY" {
		t.Fatalf("owner source = provider=%q sourceURL=%q license=%q", provider, sourceURL, licenseName)
	}
	var jobs int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM ingestion_jobs WHERE source_item_id=$1`, sourceID).Scan(&jobs); err != nil {
		t.Fatalf("query owner job: %v", err)
	}
	if jobs != 1 {
		t.Fatalf("owner job count = %d, want 1", jobs)
	}
}

func ownerImportSourceID(t *testing.T, output string) string {
	t.Helper()
	for _, field := range strings.Fields(output) {
		if sourceID, found := strings.CutPrefix(field, "source="); found && sourceID != "" {
			return sourceID
		}
	}
	t.Fatalf("owner import output = %q, want source ID", output)
	return ""
}

func fixtureImage(t *testing.T) []byte {
	t.Helper()
	imageData := image.NewRGBA(image.Rect(0, 0, 640, 400))
	for x := 0; x < 640; x++ {
		for y := 0; y < 400; y++ {
			imageData.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 80, A: 255})
		}
	}
	var output bytes.Buffer
	if err := png.Encode(&output, imageData); err != nil {
		t.Fatalf("encode image fixture: %v", err)
	}
	return output.Bytes()
}

func waitForBucket(t *testing.T, ctx context.Context, client *minio.Client, bucket string) {
	t.Helper()
	for {
		exists, err := client.BucketExists(ctx, bucket)
		if err == nil && exists {
			return
		}
		if ctx.Err() != nil {
			t.Fatalf("bucket %q was not ready: %v", bucket, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func waitForJobCompletion(t *testing.T, ctx context.Context, pool *pgxpool.Pool, jobID string) {
	t.Helper()
	for {
		var state string
		err := pool.QueryRow(ctx, `SELECT state FROM ingestion_jobs WHERE id=$1`, jobID).Scan(&state)
		if err == nil && state == string(ingestion.Completed) {
			return
		}
		if ctx.Err() != nil {
			statusContext, cancel := context.WithTimeout(context.Background(), time.Second)
			statusErr := pool.QueryRow(statusContext, `SELECT state FROM ingestion_jobs WHERE id=$1`, jobID).Scan(&state)
			cancel()
			t.Fatalf("job %s did not complete: state=%q query_error=%v", jobID, state, statusErr)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func cleanupPipelineData(t *testing.T, ctx context.Context, pool *pgxpool.Pool, objects storage.ObjectStore, sourceID string) {
	t.Helper()
	assetRows, err := pool.Query(ctx, `SELECT object_key FROM work_assets WHERE source_item_id=$1`, sourceID)
	if err != nil {
		t.Logf("list integration objects: %v", err)
		return
	}
	keys := make([]string, 0, 3)
	for assetRows.Next() {
		var key string
		if err := assetRows.Scan(&key); err != nil {
			t.Logf("scan integration object: %v", err)
			continue
		}
		keys = append(keys, key)
	}
	assetRows.Close()

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Logf("begin integration cleanup: %v", err)
		return
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM work_analyses WHERE work_id IN (SELECT work_id FROM work_assets WHERE source_item_id=$1)`, sourceID); err != nil {
		t.Logf("remove analyses: %v", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM work_attributions WHERE work_id IN (SELECT work_id FROM work_assets WHERE source_item_id=$1)`, sourceID); err != nil {
		t.Logf("remove attributions: %v", err)
	}
	if _, err := tx.Exec(ctx, `WITH removed_assets AS (DELETE FROM work_assets WHERE source_item_id=$1 RETURNING work_id) DELETE FROM works WHERE id IN (SELECT work_id FROM removed_assets)`, sourceID); err != nil {
		t.Logf("remove works: %v", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM ingestion_jobs WHERE source_item_id=$1`, sourceID); err != nil {
		t.Logf("remove jobs: %v", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM source_items WHERE id=$1`, sourceID); err != nil {
		t.Logf("remove source: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Logf("commit integration cleanup: %v", err)
	}
	for _, key := range keys {
		if err := objects.Delete(ctx, key); err != nil {
			t.Logf("remove object %q: %v", key, err)
		}
	}
}
