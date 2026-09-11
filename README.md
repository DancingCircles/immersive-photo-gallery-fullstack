# Immersive Photo Gallery API

Go backend foundation for the public photo gallery. V1 provides PostgreSQL-backed, read-only work and recommendation endpoints.

## Start locally

```powershell
docker compose up --build -d
pwsh -File scripts/smoke.ps1
docker compose down
```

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

To enable the separated DeepSeek skills, set `ENRICHMENT_ENABLED=true`, `DEEPSEEK_BASE_URL=https://api.deepseek.com`, `DEEPSEEK_API_KEY`, and `DEEPSEEK_VISION_MODEL=deepseek-v4-flash-vision-exp` in the worker environment. The scoring Skill sends the original image once; the interpretation Skill uses its saved visual evidence and the Wikimedia description without uploading the image again. A work becomes public only after both skills succeed.

To enable the Wikimedia-only daily collector, also set `DAILY_INGEST_ENABLED=true` and a contactable `WIKIMEDIA_USER_AGENT`. It starts a 20-work candidate batch at 00:10 Shanghai time, retries processing independently, and publishes a 12-work daily snapshot at or after 07:00 only once the full batch is ready. Media downloads are paced and a `429` causes a worker-wide cooldown that honors `Retry-After` or waits five minutes when none is supplied. Use `go run ./cmd/owner source daily run --date 2026-09-11` to idempotently queue a date manually. Keep all secrets outside Git. Local MinIO is exposed at `http://localhost:9001`; the API returns published display images through `/v1/works/{id}/image`.

If the default local ports are occupied, set `POSTGRES_PORT`, `API_PORT`, `MINIO_API_PORT`, and `MINIO_CONSOLE_PORT` before running Compose. Container-to-container connections remain unchanged; host-side commands must use the selected PostgreSQL and MinIO ports.
