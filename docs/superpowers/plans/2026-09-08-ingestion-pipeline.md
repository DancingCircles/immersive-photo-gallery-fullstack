# V2 素材接入与入库管线 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Deliver a retry-safe, license-gated pipeline that imports Wikimedia or owner-supplied images into MinIO and PostgreSQL without retaining rejected binaries.

**Architecture:** A modular worker claims PostgreSQL jobs through leases, invokes source/media/storage adapters, and persists each terminal outcome transactionally. The public API remains read-only; only the owner CLI creates and operates ingestion jobs.

**Tech Stack:** Go 1.27, PostgreSQL 17 with pgvector, pgx/v5, MinIO/S3-compatible object storage, MinIO Go SDK v7, `goimagehash` perceptual hashing, WebP encoder, Docker Compose, and Go built-in tests.

**Spec:** `docs/superpowers/specs/2026-09-08-ingestion-design.md`

## Global Constraints

- V2 only adds ingestion; it must not add OCR, Qwen, scoring, vectors, recommendation generation, public write routes, or the assistant.
- Only Public Domain, CC0, CC BY, and CC BY-SA assets may enter the download stage.
- A source identity and SHA-256 can create at most one work; a perceptual duplicate is terminally rejected.
- Retry only transient external errors; at most two retries after the initial attempt.
- No rejected download binary is stored in MinIO or retained in the local temporary directory.
- Object keys are immutable originals and versioned WebP derivatives.
- No source file exceeds 800 lines; maintained source directories contain six or fewer files.
- Secrets remain environment variables and never enter Compose, logs, tests, or commits.

---

## Planned file map

```text
cmd/owner/main.go                         owner-only subcommand entry point
internal/config/config.go                 add MinIO and ingestion configuration
internal/ingestion/model.go               source, job, rejection, media domain records
internal/ingestion/state.go               legal state transitions and retry rules
internal/ingestion/service.go             orchestration and license gates
internal/ingestion/service_test.go        state, gate, cleanup pipeline unit tests
internal/media/inspect.go                 decode, dimensions, SHA-256 and pHash
internal/media/derivative.go              WebP thumbnail/display transformations
internal/media/media_test.go              fixture-based inspection/derivative tests
internal/postgres/ingestion.go            source/job/rejection persistence and leases
internal/postgres/ingestion_test.go       PostgreSQL contract tests
internal/source/source.go                 source adapter interface and canonical records
internal/source/wikimedia.go              MediaWiki Commons adapter
internal/source/wikimedia_test.go         recorded-response adapter tests
internal/storage/store.go                 object store interface and object metadata
internal/storage/minio.go                 MinIO/S3 implementation
internal/storage/minio_test.go            MinIO adapter integration tests
internal/worker/runner.go                 claim and execute real ingestion jobs
migrations/00002_ingestion.sql            forward-only V2 tables and asset fields
compose.yaml                              MinIO local service, bucket init, credentials via .env
Dockerfile                                media encoder runtime/build dependency
.env.example                              non-secret local MinIO defaults
scripts/seed-wikimedia.ps1                owner source-sync example
README.md                                 V2 owner workflow and environment documentation
```

### Task 1: Configuration, MinIO environment, and schema migration

**Files:**
- Modify: `internal/config/config.go`, `internal/config/config_test.go`, `.env.example`, `compose.yaml`, `Dockerfile`
- Create: `migrations/00002_ingestion.sql`, `internal/postgres/ingestion_test.go`

**Interfaces:**
- Produces `config.IngestionConfig { TempDir, MinIOEndpoint, MinIOBucket, MinIOAccessKey, MinIOSecretKey, MinIOUseSSL, MaxAttempts }`.
- Schema creates `source_items`, `ingestion_jobs`, `rejection_records` and adds source/hash/object/processing fields needed by `work_assets`.

- [ ] **Step 1: Write failing configuration tests** for a missing MinIO bucket, invalid maximum attempts, and defaults of two retries and a process temporary directory.
- [ ] **Step 2: Run** `go test ./internal/config -run TestIngestion -v`; expect undefined ingestion configuration.
- [ ] **Step 3: Implement typed parsing**. Keep the existing `Config` constructor pure; reject a blank endpoint/bucket when ingestion is enabled and never include secret values in errors.
- [ ] **Step 4: Write a failing migration test** that verifies all three V2 tables, source identity uniqueness, SHA-256 uniqueness, and a partial index for claimable jobs.
- [ ] **Step 5: Implement `00002_ingestion.sql`** with UUID primary keys, JSONB provenance snapshots, check constraints for job/rejection states, lease timestamp, `attempt_count`, `next_attempt_at`, and a foreign key from rejection to source item. Use `FOR UPDATE SKIP LOCKED`-compatible indexes.
- [ ] **Step 6: Add MinIO Compose service** using local values only, a health check, named volume, and a bucket-initialization container. Ensure API/worker do not depend on it until their V2 wiring task.
- [ ] **Step 7: Verify** `go test ./internal/config ./internal/postgres -v` against Compose PostgreSQL and `docker compose config --quiet`.
- [ ] **Step 8: Commit** `git add internal/config internal/postgres migrations compose.yaml Dockerfile .env.example && git commit -m "feat(ingestion): 建立任务与媒体存储基础"`.

### Task 2: Ingestion domain state machine and license rules

**Files:**
- Create: `internal/ingestion/model.go`, `internal/ingestion/state.go`, `internal/ingestion/service.go`, `internal/ingestion/service_test.go`

**Interfaces:**
- Produces `type JobRepository interface { Claim(context.Context, string, time.Duration) (Job, error); Complete(context.Context, JobResult) error; Reject(context.Context, Rejection) error; Retry(context.Context, Job, error) error }`.
- Produces `type SourceRecord`, `type Job`, `type Rejection`, `type ProcessedMedia`, `ValidateLicense(SourceRecord) error`, and `CanTransition(from, to JobState) bool`.

- [ ] **Step 1: Write failing tests** for the allowed license set, missing creator/source/license rejection, valid transition sequence, illegal backward transition, two-retry ceiling, and terminal rejection without media object keys.
- [ ] **Step 2: Run** `go test ./internal/ingestion -run 'Test(License|Transition|Retry)' -v`; expect missing package symbols.
- [ ] **Step 3: Implement immutable domain records and sentinel errors**: `ErrLicenseRejected`, `ErrInvalidTransition`, `ErrRetryExhausted`, `ErrExactDuplicate`, `ErrPerceptualDuplicate`, `ErrInvalidMedia`.
- [ ] **Step 4: Implement state/retry policy**. A retryable failure moves to `queued` with an exponential bounded delay; attempt number greater than three becomes terminal `failed`. Only HTTP timeout/429/5xx and object-store temporary errors classify retryable.
- [ ] **Step 5: Implement `Service.Process` orchestration boundary** with injected downloader, inspector, deduplicator, store, and repository. It must defer temporary-file cleanup before any external call.
- [ ] **Step 6: Verify** `go test ./internal/ingestion -v` and `go vet ./internal/ingestion`.
- [ ] **Step 7: Commit** `git add internal/ingestion && git commit -m "feat(ingestion): 定义任务状态与许可门槛"`.

### Task 3: PostgreSQL source, job lease, idempotency, and rejection repository

**Files:**
- Create: `internal/postgres/ingestion.go`
- Modify: `internal/postgres/ingestion_test.go`

**Interfaces:**
- Implements `ingestion.JobRepository`.
- Produces `postgres.NewIngestionRepository(pool *pgxpool.Pool) *IngestionRepository`, `UpsertSource(context.Context, ingestion.SourceRecord) (ingestion.SourceRecord, error)`, and `Enqueue(context.Context, sourceID uuid.UUID) (ingestion.Job, error)`.

- [ ] **Step 1: Add failing PostgreSQL tests** for source upsert idempotency, one active job per source, two concurrent claimers receiving different jobs, expired lease recovery, retry delay, exact SHA duplicate lookup, and rejection record without object key or binary column.
- [ ] **Step 2: Run** `go test ./internal/postgres -run TestIngestionRepository -v` with `TEST_DATABASE_URL`; expect missing adapter methods.
- [ ] **Step 3: Implement source upsert and enqueue SQL** using `ON CONFLICT (provider, external_id)`, constrained states, and parameterized statements.
- [ ] **Step 4: Implement job leasing** using a transaction plus `FOR UPDATE SKIP LOCKED`, setting lease owner/until atomically. Return `ingestion.ErrNoJob` rather than polling forever.
- [ ] **Step 5: Implement success/retry/reject transactions** so source state, job state, work/assets, and compact rejection audit cannot diverge. Remove source temporary URI on terminal transitions.
- [ ] **Step 6: Verify** the focused tests and `go test ./internal/postgres -v` against Compose PostgreSQL.
- [ ] **Step 7: Commit** `git add internal/postgres && git commit -m "feat(ingestion): 实现来源与任务队列仓储"`.

### Task 4: Object storage and deterministic media processing

**Files:**
- Create: `internal/storage/store.go`, `internal/storage/minio.go`, `internal/storage/minio_test.go`, `internal/media/inspect.go`, `internal/media/derivative.go`, `internal/media/media_test.go`
- Modify: `go.mod`, `go.sum`, `Dockerfile`

**Interfaces:**
- Produces `storage.ObjectStore.PutImmutable(ctx, key string, body io.Reader, size int64, contentType string) (storage.Object, error)` and `storage.ObjectStore.Delete(ctx, key string) error`.
- Produces `media.Inspect(path string) (media.Inspection, error)`, `media.CreateDerivatives(sourcePath, outputDir string) ([]media.Derivative, error)`, `media.ObjectKeys(workID, sha256, extension string) media.Keys`.

- [ ] **Step 1: Write failing media tests** using tiny generated image fixtures: broken image rejection, minimum dimension rejection, deterministic SHA-256, stable perceptual hash, `thumb-480-v1.webp`, and display width capped at 1600.
- [ ] **Step 2: Run** `go test ./internal/media -v`; expect missing package symbols.
- [ ] **Step 3: Add only required dependencies**: MinIO Go SDK, perceptual hash library, and a WebP encoder supported by Windows development and Linux Docker builds. Pin them in `go.mod`; install required Docker runtime libraries in the build image if the encoder uses CGO.
- [ ] **Step 4: Implement inspection and derivatives**. Decode before hashing; reject zero/undersized dimensions; preserve original extension only for immutable original key; write derivatives only under a caller-provided temporary directory.
- [ ] **Step 5: Write failing fake-store tests** for immutable object collision, exact key layout, and no key deletion after a successful put.
- [ ] **Step 6: Implement MinIO adapter** with context-bounded `PutObject`, bucket existence check, `If-None-Match`/object-exists collision guard, server-side content type, and safe error classification.
- [ ] **Step 7: Verify** `go test ./internal/media ./internal/storage -v`; then run MinIO-backed adapter test through Compose.
- [ ] **Step 8: Commit** `git add internal/media internal/storage go.mod go.sum Dockerfile && git commit -m "feat(media): 增加图像处理与对象存储"`.

### Task 5: Pipeline composition, deduplication, and worker execution

**Files:**
- Modify: `internal/ingestion/service.go`, `internal/ingestion/service_test.go`, `internal/worker/runner.go`, `internal/worker/runner_test.go`, `cmd/worker/main.go`

**Interfaces:**
- Consumes `ingestion.JobRepository`, `storage.ObjectStore`, and `media.Inspection`.
- Produces `worker.NewRunner(repository ingestion.JobRepository, processor *ingestion.Service, concurrency int, logger *slog.Logger) *Runner` and `Run(context.Context) error`.

- [ ] **Step 1: Write failing pipeline tests** for exact duplicate before upload, near duplicate before upload, successful upload of original plus two derivatives, cleanup after each terminal path, and transient downloader failure re-queueing exactly twice.
- [ ] **Step 2: Run** `go test ./internal/ingestion ./internal/worker -run 'Test(Pipeline|Runner)' -v`; expect behavior failures.
- [ ] **Step 3: Implement duplicate queries and process sequence**: validate provenance, download, inspect, SHA lookup, pHash lookup, allocate work ID, generate derivatives, put original/derivatives, then complete the database transaction.
- [ ] **Step 4: Implement compensation**. If an object was uploaded but persistence fails, delete only objects created by this attempt. If persistence succeeds, never delete the immutable original as part of a retry.
- [ ] **Step 5: Replace the placeholder worker loop** with claim/process/concurrency behavior. On cancellation, stop claiming, allow in-flight work to finish within the configured shutdown timeout, and release/expire leases safely.
- [ ] **Step 6: Wire real dependencies in `cmd/worker/main.go`** from validated configuration; API remains unchanged except shared migration startup.
- [ ] **Step 7: Verify** `go test ./internal/ingestion ./internal/worker -v` and `go vet ./cmd/worker ./internal/ingestion ./internal/worker`.
- [ ] **Step 8: Commit** `git add cmd/worker internal/ingestion internal/worker && git commit -m "feat(worker): 执行可重试素材入库管线"`.

### Task 6: Wikimedia adapter and owner CLI

**Files:**
- Create: `internal/source/source.go`, `internal/source/wikimedia.go`, `internal/source/wikimedia_test.go`, `cmd/owner/main.go`, `scripts/seed-wikimedia.ps1`
- Modify: `README.md`, `Makefile`

**Interfaces:**
- Produces `source.Adapter.List(ctx context.Context, query source.Query) ([]ingestion.SourceRecord, error)` and `source.WikimediaAdapter` with injected base URL and HTTP client.
- CLI commands: `owner source sync --query <term>`, `owner import --file <path> --source-url <url> --license <id> --creator <name>`, `owner jobs retry --id <uuid>`, `owner rejections inspect --limit <n>`.

- [ ] **Step 1: Write recorded HTTP-response tests** covering Commons file metadata conversion, authorship/URL preservation, allowed-license normalization, missing-license rejection, malformed response, and 429 retry classification.
- [ ] **Step 2: Run** `go test ./internal/source -v`; expect missing adapter symbols.
- [ ] **Step 3: Implement the Wikimedia API adapter** with explicit user agent, 10-second client timeout, pagination token handling, and no result-side image binary download.
- [ ] **Step 4: Write failing CLI command tests** for required manual-import provenance flags and source-sync enqueue count. Use injected dependencies; do not invoke a real network in tests.
- [ ] **Step 5: Implement owner CLI** with a small standard-library flag command tree. Never log `DATABASE_URL`, MinIO secret, or signed URLs.
- [ ] **Step 6: Document** environment variables, MinIO console URL, source sync, manual import, retry, rejection inspection, and cleanup commands in README/Makefile.
- [ ] **Step 7: Verify** `go test ./internal/source ./cmd/owner -v`, `go vet ./cmd/owner ./internal/source`, and manual `go run ./cmd/owner --help`.
- [ ] **Step 8: Commit** `git add cmd/owner internal/source scripts README.md Makefile && git commit -m "feat(source): 接入 Wikimedia 与 owner 命令行"`.

### Task 7: Full Compose pipeline verification and progress handoff

**Files:**
- Modify: `scripts/smoke.ps1`, `scripts/smoke.sh`, `docs/progress.md`, `README.md`
- Create: `tests/integration/ingestion_pipeline_test.go`

**Interfaces:**
- Consumes the owner CLI, Worker, MinIO, PostgreSQL and the V2 pipeline.
- Produces a repeatable integration test that uses a local HTTP fixture, not a live third-party image.

- [ ] **Step 1: Write a failing end-to-end test** that creates a locally served licensed image source, enqueues it, runs one worker pass, and expects completed job, original/thumbnail/display objects, persisted hashes, and zero rejection records.
- [ ] **Step 2: Run** `go test ./tests/integration -run TestIngestionPipeline -v` with Compose URLs; expect failure before final wiring.
- [ ] **Step 3: Add smoke checks** that wait for PostgreSQL, MinIO, and API readiness, then execute one owner import through a fixture and assert no public write endpoint exists.
- [ ] **Step 4: Execute the full verification**:

```powershell
go test ./...
go vet ./...
docker compose config --quiet
docker compose up -d --build
pwsh -File scripts/smoke.ps1
docker compose down
```

- [ ] **Step 5: Update `docs/progress.md`** only after every command succeeds; mark V2 complete and leave V3–V6 unchanged.
- [ ] **Step 6: Commit** `git add tests scripts README.md docs/progress.md && git commit -m "test(ingestion): 验证端到端素材入库流程"`.

## Self-review record

- Coverage: source policy, license gate, queue/lease/retry behavior, temporary cleanup, exact/perceptual deduplication, MinIO storage, derivative generation, owner CLI, and Compose acceptance each map to a task.
- Scope: all AI enrichment, vector search, recommendation scheduling, public administration and frontend integration remain explicitly deferred.
- File limits: each proposed source directory has no more than six production/support files; no planned implementation file combines unrelated responsibilities.
- Type consistency: Tasks 2–5 share `ingestion.JobRepository`; Task 3 provides it, Task 4 provides media/storage adapters, and Task 5 composes them into the Worker.
