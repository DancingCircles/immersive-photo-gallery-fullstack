# Backend Foundation Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Deliver a locally runnable and tested Go content API backed by PostgreSQL, with the work and recommendation read contracts required by the existing gallery frontend.

**Architecture:** Build a modular monolith with separate API and worker binaries. Domain rules remain independent of HTTP and PostgreSQL; adapters implement repository interfaces, and Docker Compose supplies only local PostgreSQL.

**Tech Stack:** Go 1.27, PostgreSQL 17 with pgvector, pgx/v5, embedded versioned SQL migrations, standard `net/http`, Docker Compose, and Go's built-in testing package.

**Spec:** `docs/specs/backend-design.md`

## Global Constraints

- The public service is read-only; no public registration, login, upload, or administration UI.
- Browser-facing data uses `{ "data": ... }` and `{ "error": { "code", "message", "requestId" } }` envelopes.
- Work IDs are stable strings; retired works return HTTP 410 and unknown works return HTTP 404.
- Pagination cursors are opaque and `limit` is clamped to 1 through 60.
- Recommendation snapshots contain exactly 12 ordered works once recommendation publishing is enabled.
- Configuration comes from environment variables and secrets are never committed.
- No file may exceed 800 lines and no maintained source directory may contain more than six files.
- Every production behavior is introduced with a failing test first.

---

## Planned file map

```text
cmd/
  api/main.go                    HTTP process composition
  worker/main.go                 worker process lifecycle
internal/
  config/config.go              environment parsing and validation
  content/model.go              public domain records
  content/repository.go         read repository interface
  content/service.go            query normalization and errors
  httpapi/router.go             route registration and middleware
  httpapi/response.go           JSON envelopes
  httpapi/works.go              list/detail handlers
  httpapi/recommendations.go    dated/current handlers
  postgres/pool.go              pgx pool construction
  postgres/content.go           content read repository
  worker/runner.go              graceful worker lifecycle
migrations/
  00001_foundation.sql          extensions, enums, core tables, indexes
tests/integration/              PostgreSQL-backed contract tests
Dockerfile                      multi-stage API/worker image
compose.yaml                    local PostgreSQL and app services
.env.example                    non-secret development defaults
Makefile                        repeatable development commands
go.mod                          module and dependency versions
```

### Task 1: Module, configuration, and process lifecycle

**Files:**
- Create: `go.mod`
- Create: `.gitignore`
- Create: `.env.example`
- Create: `internal/config/config.go`
- Create: `internal/config/config_test.go`
- Create: `cmd/api/main.go`
- Create: `cmd/worker/main.go`
- Create: `internal/worker/runner.go`
- Create: `internal/worker/runner_test.go`

**Interfaces:**
- Produces: `config.Load() (config.Config, error)` with `HTTPAddr`, `DatabaseURL`, `ShutdownTimeout`, `WorkerConcurrency`, and `LogLevel`.
- Produces: `worker.Run(ctx context.Context, logger *slog.Logger) error`.

- [ ] **Step 1: Write failing configuration tests**

Test that missing `DATABASE_URL` returns `config: DATABASE_URL is required`, `WORKER_CONCURRENCY=0` is rejected, and defaults are `:8080`, `10s`, concurrency `1`, and log level `info`.

- [ ] **Step 2: Run the focused test**

Run: `go test ./internal/config -run TestLoad -v`

Expected: FAIL because `config.Load` does not exist.

- [ ] **Step 3: Implement typed environment parsing**

Implement `Load` without global mutable configuration. Parse durations with `time.ParseDuration`, positive integers with `strconv.Atoi`, and return field-specific errors wrapped with `config:`.

- [ ] **Step 4: Add cancellation lifecycle tests and implementation**

Test `worker.Run` with an already-cancelled context and assert it returns `context.Canceled`. Compose both binaries with `signal.NotifyContext` for `SIGINT`/`SIGTERM` and a bounded shutdown context.

- [ ] **Step 5: Verify Task 1**

Run: `go test ./internal/config ./internal/worker -v`

Expected: PASS.

- [ ] **Step 6: Commit Task 1**

```bash
git add go.mod .gitignore .env.example cmd internal/config internal/worker
git commit -m "chore(platform): 初始化 Go 服务运行骨架"
```

### Task 2: Domain contract and query service

**Files:**
- Create: `internal/content/model.go`
- Create: `internal/content/repository.go`
- Create: `internal/content/service.go`
- Create: `internal/content/service_test.go`

**Interfaces:**
- Produces: `content.Repository` with `ListWorks`, `GetWork`, `GetRecommendation`, and `GetCurrentRecommendation`.
- Produces: `content.Service` methods with the same operations and normalized inputs.
- Produces: sentinel errors `ErrNotFound`, `ErrRetired`, and `ErrRecommendationUnavailable`.

- [ ] **Step 1: Define failing service tests with an in-memory fake**

Cover limit defaulting to 48, clamping above 60, trimming query/filter values, rejecting malformed dates, mapping retired works separately from unknown works, and rejecting recommendation results that do not contain exactly 12 items.

- [ ] **Step 2: Run the focused test**

Run: `go test ./internal/content -run TestService -v`

Expected: FAIL because the content package is not implemented.

- [ ] **Step 3: Implement domain records**

Define `ImageAsset`, `Attribution`, `AIAnalysis`, `WorkSummary`, `WorkDetail`, `CursorPage[T]`, `WorkFilters`, `Recommendation`, and `RecommendationItem`. JSON names must match the frontend contract except the deliberate `recommendations` rename.

- [ ] **Step 4: Implement the repository boundary and service rules**

Use `context.Context` as the first parameter of every repository/service method. Keep cursor contents opaque outside repository adapters. Validate dates with layout `2006-01-02`.

- [ ] **Step 5: Verify Task 2**

Run: `go test ./internal/content -v`

Expected: PASS.

- [ ] **Step 6: Commit Task 2**

```bash
git add internal/content
git commit -m "feat(content): 定义作品查询领域契约"
```

### Task 3: PostgreSQL foundation and migrations

**Files:**
- Create: `migrations/00001_foundation.sql`
- Create: `migrations/embed.go`
- Create: `internal/postgres/pool.go`
- Create: `internal/postgres/migrate.go`
- Create: `internal/postgres/migrate_test.go`
- Create: `tests/integration/postgres_test.go`

**Interfaces:**
- Produces: `postgres.Open(ctx context.Context, databaseURL string) (*pgxpool.Pool, error)`.
- Produces: `postgres.Migrate(ctx context.Context, pool *pgxpool.Pool) error`.
- Consumes: domain field definitions from Task 2.

- [ ] **Step 1: Write a failing migration integration test**

Read `TEST_DATABASE_URL`; skip only when it is empty. Apply the migration twice, assert idempotent startup behavior, and verify the required tables and `pg_trgm`, `vector`, and `uuid-ossp` extensions exist.

- [ ] **Step 2: Run the focused test against Compose PostgreSQL**

Run: `docker compose up -d postgres && go test ./internal/postgres -run TestMigrate -v`

Expected: FAIL because migration support and schema do not exist.

- [ ] **Step 3: Implement the foundation schema**

Create the records specified in the design document with UUID primary keys, stable unique public IDs, timestamptz timestamps, JSONB license/model snapshots, explicit check constraints for score ranges and states, ordered recommendation items, and foreign keys that prevent accidental loss of published provenance.

- [ ] **Step 4: Implement pool and embedded migration startup**

Ping with a five-second context deadline. Configure conservative pool defaults and expose them through environment variables only when operational evidence requires tuning.

- [ ] **Step 5: Verify Task 3**

Run: `go test ./internal/postgres ./tests/integration -v`

Expected: PASS with `TEST_DATABASE_URL` configured.

- [ ] **Step 6: Commit Task 3**

```bash
git add migrations internal/postgres tests/integration
git commit -m "feat(storage): 建立内容数据库基础结构"
```

### Task 4: PostgreSQL content repository

**Files:**
- Create: `internal/postgres/content.go`
- Create: `internal/postgres/content_test.go`
- Modify: `tests/integration/postgres_test.go`

**Interfaces:**
- Implements: `content.Repository` from Task 2.
- Consumes: `pgxpool.Pool` from Task 3.

- [ ] **Step 1: Write failing repository contract tests**

Seed active, recommendation-eligible, and retired works. Verify stable ordering by `(published_at DESC, id DESC)`, opaque cursor continuation without duplicates, all structured filters, 404/410 distinction, dated recommendation order, and current recommendation lookup.

- [ ] **Step 2: Run the focused contract test**

Run: `go test ./internal/postgres -run TestContentRepository -v`

Expected: FAIL because the repository methods do not exist.

- [ ] **Step 3: Implement keyset pagination and reads**

Encode cursor state as URL-safe base64 JSON containing version, published time, and public ID. Decode strictly and return a typed invalid-cursor error. Select only published gallery/recommendation-eligible works from list queries.

- [ ] **Step 4: Implement filters and recommendation reads**

Use parameterized SQL exclusively. Join canonical tag groups for composition, color, light, and orientation filters. Preserve recommendation item position and reject incomplete snapshots at the service boundary.

- [ ] **Step 5: Verify Task 4**

Run: `go test ./internal/postgres ./internal/content -v`

Expected: PASS.

- [ ] **Step 6: Commit Task 4**

```bash
git add internal/postgres tests/integration
git commit -m "feat(content): 实现 PostgreSQL 内容查询"
```

### Task 5: HTTP envelopes, middleware, and health routes

**Files:**
- Create: `internal/httpapi/response.go`
- Create: `internal/httpapi/middleware.go`
- Create: `internal/httpapi/health.go`
- Create: `internal/httpapi/router.go`
- Create: `internal/httpapi/router_test.go`

**Interfaces:**
- Produces: `httpapi.NewRouter(service *content.Service, readiness func(context.Context) error, logger *slog.Logger) http.Handler`.
- Consumes: `content.Service` from Task 2.

- [ ] **Step 1: Write failing envelope and health tests**

Verify JSON content type, request ID response header, `{data: ...}` success shape, safe `{error: ...}` failure shape, `/healthz` liveness without database access, and `/readyz` returning 503 when readiness fails.

- [ ] **Step 2: Run the focused tests**

Run: `go test ./internal/httpapi -run 'Test(Response|Health|Ready)' -v`

Expected: FAIL because the HTTP package does not exist.

- [ ] **Step 3: Implement safe response helpers and middleware**

Use `encoding/json`, generate a request ID when the inbound header is missing, recover panics without exposing internal errors, log status/duration/request ID, and set conservative server read-header/write/idle timeouts.

- [ ] **Step 4: Implement health and readiness routes**

`/healthz` returns 200 after process startup. `/readyz` performs a bounded database ping through the injected callback and returns 503 on failure.

- [ ] **Step 5: Verify Task 5**

Run: `go test ./internal/httpapi -v`

Expected: PASS.

- [ ] **Step 6: Commit Task 5**

```bash
git add internal/httpapi cmd/api/main.go
git commit -m "feat(api): 增加服务探针与统一响应"
```

### Task 6: Work and recommendation HTTP handlers

**Files:**
- Create: `internal/httpapi/works.go`
- Create: `internal/httpapi/recommendations.go`
- Create: `internal/httpapi/works_test.go`
- Create: `internal/httpapi/recommendations_test.go`
- Modify: `internal/httpapi/router.go`

**Interfaces:**
- Consumes: `content.Service` methods from Task 2.
- Produces: the public routes in section 12 of the design spec.

- [ ] **Step 1: Write failing handler tests**

Use a fake repository through the real service. Verify parsing for every documented filter, limit clamping, opaque cursor forwarding, URL-decoded work IDs, date validation, current recommendations, 404/410/503 mappings, and exact JSON envelopes.

- [ ] **Step 2: Run the focused handler tests**

Run: `go test ./internal/httpapi -run 'Test(Works|WorkDetail|Recommendation)' -v`

Expected: FAIL because handlers are not registered.

- [ ] **Step 3: Implement work routes**

Use Go 1.25 `http.ServeMux` method patterns. Reject repeated single-value query parameters, unknown structured filter keys, invalid years/scores, and malformed limits with HTTP 400 and stable error codes.

- [ ] **Step 4: Implement recommendation routes**

Register `/v1/recommendations/current` before the dated parameter route. Return `RECOMMENDATION_UNAVAILABLE` as 404 when a snapshot does not exist and reject snapshots that violate the 12-item invariant.

- [ ] **Step 5: Verify Task 6**

Run: `go test ./internal/httpapi ./internal/content -v`

Expected: PASS.

- [ ] **Step 6: Commit Task 6**

```bash
git add internal/httpapi
git commit -m "feat(api): 提供作品与推荐查询接口"
```

### Task 7: Docker Compose and end-to-end smoke test

**Files:**
- Create: `Dockerfile`
- Create: `compose.yaml`
- Create: `Makefile`
- Create: `scripts/smoke.ps1`
- Create: `scripts/smoke.sh`
- Create: `README.md`
- Modify: `docs/progress.md`

**Interfaces:**
- Consumes: API and migrations from Tasks 1 through 6.
- Produces: `docker compose up --build` local environment and cross-platform smoke commands.

- [ ] **Step 1: Write smoke scripts before container wiring**

Both scripts must wait on `/readyz` with a bounded retry count, then assert `/healthz`, an empty `/v1/works?limit=48` page, and the JSON error envelope for an unknown work.

- [ ] **Step 2: Verify the smoke test fails before Compose exists**

Run: `pwsh -File scripts/smoke.ps1`

Expected: FAIL because the service is not running.

- [ ] **Step 3: Implement the multi-stage image and Compose services**

Build statically linked `api` and `worker` binaries in one build stage and select the command per service. Add PostgreSQL health checks, named database volume, dependency conditions, non-root application user, `.env` loading, and no embedded secrets.

- [ ] **Step 4: Add repeatable commands and operator documentation**

Document exact environment keys, startup, migration, test, smoke, shutdown, and volume backup commands. The Makefile must expose `test`, `vet`, `compose-up`, `compose-down`, `migrate`, and `smoke`.

- [ ] **Step 5: Run the complete V1 verification**

Run:

```bash
go test ./...
go vet ./...
docker compose config --quiet
docker compose up -d --build
pwsh -File scripts/smoke.ps1
docker compose down
```

Expected: every command exits zero; smoke checks receive the documented statuses and envelopes.

- [ ] **Step 6: Update progress and commit Task 7**

Mark only verified V1 items complete in `docs/progress.md`.

```bash
git add Dockerfile compose.yaml Makefile scripts README.md docs/progress.md
git commit -m "chore(platform): 完成本地容器化开发环境"
```

## Self-review record

- Spec coverage: V1 foundation, database, query API, process lifecycle, Docker, and verification each map to an implementation task.
- Deferred scope: ingestion, AI enrichment, hybrid search, recommendation generation, frontend integration, and the assistant remain explicitly outside this V1 plan and each requires its own later plan.
- Placeholder scan: no implementation step contains an unresolved placeholder or unspecified error-handling instruction.
- Type consistency: `content.Repository`, `content.Service`, `postgres.Open`, `postgres.Migrate`, and `httpapi.NewRouter` are defined before consumers use them.
