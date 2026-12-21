# Immersive Photo Gallery API

Go backend foundation for the public photo gallery. V1 provides PostgreSQL-backed, read-only work and recommendation endpoints.

## Start locally

```powershell
docker compose up --build -d
pwsh -File scripts/smoke.ps1
docker compose down
```

Compose waits for PostgreSQL readiness and successful bucket creation before starting
the API and worker. The pinned MinIO client initializes the bucket idempotently.
New databases use PostgreSQL 17 Bookworm. For an existing PostgreSQL 17 volume
with the legacy vector extension and glibc 2.36, set
`POSTGRES_IMAGE=pgvector/pgvector:pg17-bookworm` in the ignored `backend/.env`
before startup. This keeps historical columns readable without enabling vector search.
Use the same override for backups. Never delete the volume to switch images.

Run the full suite, including PostgreSQL and MinIO integration coverage, against
an automatically created temporary database:

```powershell
pwsh -File scripts/test-integration.ps1
```

The test runner refuses to use a database whose name does not start with
`test_` or `audit_`, protecting the local development database from destructive
fixtures. It runs database-owning packages serially so their table resets cannot
interfere with one another.

The API listens on `http://localhost:8080`; PostgreSQL is local-only development data. Configuration defaults are in `.env.example`. Do not commit a real `.env` file.

## Owner ingestion workflow

The public API remains read-only. Ingestion is operated only through the owner command, using the same `DATABASE_URL` configuration as the API.

```powershell
# Preview commands without loading runtime configuration.
go run ./cmd/owner --help

# Query one Wikimedia Commons result page and queue valid or rejectable records.
go run ./cmd/owner source sync --query "landscape" --limit 10

# Requeue a failed job, or inspect compact rejection metadata.
go run ./cmd/owner jobs retry --id <job-uuid>
go run ./cmd/owner rejections inspect --limit 20

# Manual visibility controls remain available for exceptional curator actions.
go run ./cmd/owner works publish --id <public-work-id>
go run ./cmd/owner works unpublish --id <public-work-id>
```

To enable the separated DeepSeek skills, set `ENRICHMENT_ENABLED=true`, `DEEPSEEK_BASE_URL=https://api.deepseek.com`, `DEEPSEEK_API_KEY`, and `DEEPSEEK_VISION_MODEL=deepseek-v4-flash-vision-exp` in the worker environment. Before an image is stored, the vision model performs a strict exhibition-selection pass: ordinary headshots, beauty portraits, casual snapshots, and isolated ordinary macro shots are rejected; authored portraiture remains eligible. Selected works are then scored and interpreted. A work becomes public only after both skills succeed.

To enable the Wikimedia-only daily collector, also set `DAILY_INGEST_ENABLED=true` and a contactable `WIKIMEDIA_USER_AGENT`. It starts a 20-work candidate batch at 00:10 Shanghai time and retries processing independently. Once that batch reaches its published target, it generates one immutable recommendation from all works published during the previous seven days, ranking newness (60%) above quality score (40%), then confidence. Media downloads are paced and a `429` causes a worker-wide cooldown that honors `Retry-After` or waits five minutes when none is supplied. Use `go run ./cmd/owner source daily run --date 2026-09-11` to idempotently queue a date manually. Keep all secrets outside Git. Local MinIO is exposed at `http://localhost:9001`; the API returns published display images through `/v1/works/{id}/image`.

Public work search uses normalized Chinese keywords and synonyms, tags, and image interpretation text. PostgreSQL ranks matching works using trigram similarity and full-text search.

For an existing database volume, keep its original database image by setting POSTGRES_IMAGE when running Compose. Fresh volumes use standard PostgreSQL 17.

If the default local ports are occupied, set `POSTGRES_PORT`, `API_PORT`, `MINIO_API_PORT`, and `MINIO_CONSOLE_PORT` before running Compose. Container-to-container connections remain unchanged; host-side commands must use the selected PostgreSQL and MinIO ports.

## Export a published catalogue

Run from the backend directory with the same database and MinIO configuration as the API.

```powershell
go run ./cmd/owner catalog export --output ../gallery-export
node ../frontend/scripts/validate-catalog.mjs ../gallery-export
```

The command writes a complete snapshot to a new directory, with catalogue JSON under shared/catalog and published display images and thumbnails under frontend/public/art/exported. It preserves attribution, includes image analysis and picks up to 12 recent works for the featured page. A missing asset or invalid record aborts the export.

Review the snapshot before copying its shared/catalog files and frontend/public/art/exported into the checkout. Replacing the catalogue replaces the displayed selection. If a work was withdrawn, remove its previously exported static files from the checkout as part of that release. Run the catalogue validator before committing.

```powershell
node frontend/scripts/validate-catalog.mjs
```
