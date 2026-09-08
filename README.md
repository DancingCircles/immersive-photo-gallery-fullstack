# Immersive Photo Gallery API

Go backend foundation for the public photo gallery. V1 provides PostgreSQL-backed, read-only work and recommendation endpoints.

## Start locally

```powershell
docker compose up --build -d
pwsh -File scripts/smoke.ps1
docker compose down
```

The API listens on `http://localhost:8080`; PostgreSQL is local-only development data. Configuration defaults are in `.env.example`. Do not commit a real `.env` file.
