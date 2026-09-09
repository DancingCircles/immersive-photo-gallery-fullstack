$ErrorActionPreference = 'Stop'
$attempts = 20
$apiPort = if ($env:API_PORT) { $env:API_PORT } else { '8080' }
$minioPort = if ($env:MINIO_API_PORT) { $env:MINIO_API_PORT } else { '9000' }
for ($attempt = 1; $attempt -le $attempts; $attempt++) {
  try {
    $ready = Invoke-WebRequest -UseBasicParsing "http://localhost:$apiPort/readyz"
    if ($ready.StatusCode -eq 200) { break }
  } catch {}
  Start-Sleep -Seconds 1
}
if ($attempt -gt $attempts) { throw 'API did not become ready' }

for ($attempt = 1; $attempt -le $attempts; $attempt++) {
  try {
    $minio = Invoke-WebRequest -UseBasicParsing "http://localhost:$minioPort/minio/health/live"
    if ($minio.StatusCode -eq 200) { break }
  } catch {}
  Start-Sleep -Seconds 1
}
if ($attempt -gt $attempts) { throw 'MinIO did not become ready' }

$health = Invoke-WebRequest -UseBasicParsing "http://localhost:$apiPort/healthz"
if ($health.StatusCode -ne 200) { throw 'health check failed' }
$works = Invoke-RestMethod "http://localhost:$apiPort/v1/works?limit=48"
if ($null -eq $works.data.items) { throw 'works response is not a data page' }
try { Invoke-WebRequest -UseBasicParsing "http://localhost:$apiPort/v1/works/unknown" | Out-Null; throw 'unknown work unexpectedly succeeded' } catch {
  if ($_.Exception.Response.StatusCode.value__ -ne 404) { throw }
}
try { Invoke-WebRequest -UseBasicParsing -Method Post "http://localhost:$apiPort/v1/works" | Out-Null; throw 'public write endpoint unexpectedly succeeded' } catch {
  if ($_.Exception.Response.StatusCode.value__ -ne 405) { throw }
}
Write-Output 'Smoke checks passed.'
