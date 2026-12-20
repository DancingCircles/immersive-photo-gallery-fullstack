# Immersive Photo Gallery API

Go backend foundation for the public photo gallery. V1 provides PostgreSQL-backed, read-only work and recommendation endpoints.

## Start locally

```powershell
docker compose up --build -d
pwsh -File scripts/smoke.ps1
docker compose down
```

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

Public work search combines normalized Chinese keyword/synonym matching, tags, AI analysis text, PostgreSQL trigram/full-text search, and optional multimodal vector retrieval. It does not open an AI conversation: set `SEARCH_EMBEDDING_ENABLED=true` with a multimodal embedding endpoint (for example DashScope's `tongyi-embedding-vision-flash`), model, and API key. The worker embeds the stored display image; the API embeds the user's text query in the same cross-modal space. If the embedding provider is unavailable, search automatically falls back to lexical matching.

If the default local ports are occupied, set `POSTGRES_PORT`, `API_PORT`, `MINIO_API_PORT`, and `MINIO_CONSOLE_PORT` before running Compose. Container-to-container connections remain unchanged; host-side commands must use the selected PostgreSQL and MinIO ports.
