$ErrorActionPreference = 'Stop'
$attempts = 20
for ($attempt = 1; $attempt -le $attempts; $attempt++) {
  try {
    $ready = Invoke-WebRequest -UseBasicParsing http://localhost:8080/readyz
    if ($ready.StatusCode -eq 200) { break }
  } catch {}
  Start-Sleep -Seconds 1
}
if ($attempt -gt $attempts) { throw 'API did not become ready' }

$health = Invoke-WebRequest -UseBasicParsing http://localhost:8080/healthz
if ($health.StatusCode -ne 200) { throw 'health check failed' }
$works = Invoke-RestMethod http://localhost:8080/v1/works?limit=48
if ($null -eq $works.data.items) { throw 'works response is not a data page' }
try { Invoke-WebRequest -UseBasicParsing http://localhost:8080/v1/works/unknown | Out-Null; throw 'unknown work unexpectedly succeeded' } catch {
  if ($_.Exception.Response.StatusCode.value__ -ne 404) { throw }
}
Write-Output 'Smoke checks passed.'
