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

# Queue a locally owned file with mandatory provenance. Run the worker on the
# same machine for file imports; a Docker worker cannot access host file paths.
go run ./cmd/owner import --file .\photo.jpg --source-url "https://example.com/photo" --license "CC BY" --license-url "https://creativecommons.org/licenses/by/4.0/" --creator "Example Creator"

# Requeue a failed job, or inspect compact rejection metadata.
go run ./cmd/owner jobs retry --id <job-uuid>
go run ./cmd/owner rejections inspect --limit 20
```

Local MinIO is exposed at `http://localhost:9001`. Its development-only credentials and bucket name are listed in `.env.example`; replace them outside local development. The `owner` binary is included in the container image for controlled environments, but manual file imports require a worker that can read the referenced local path.

If the default local ports are occupied, set `POSTGRES_PORT`, `API_PORT`, `MINIO_API_PORT`, and `MINIO_CONSOLE_PORT` before running Compose. Container-to-container connections remain unchanged; host-side commands must use the selected PostgreSQL and MinIO ports.
