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

# After checking the automated analysis, explicitly control public visibility.
go run ./cmd/owner works publish --id <public-work-id>
go run ./cmd/owner works unpublish --id <public-work-id>
```

To enable automatic DeepSeek Vision analysis, set `ENRICHMENT_ENABLED=true`, `DEEPSEEK_BASE_URL=https://api.deepseek.com`, `DEEPSEEK_API_KEY`, and `DEEPSEEK_VISION_MODEL=deepseek-v4-flash-vision-exp` in the worker environment. Keep the key outside Git. Local MinIO is exposed at `http://localhost:9001`; the API returns published display images through `/v1/works/{id}/image`.

If the default local ports are occupied, set `POSTGRES_PORT`, `API_PORT`, `MINIO_API_PORT`, and `MINIO_CONSOLE_PORT` before running Compose. Container-to-container connections remain unchanged; host-side commands must use the selected PostgreSQL and MinIO ports.
