$ErrorActionPreference = 'Stop'

$databaseName = 'test_' + [guid]::NewGuid().ToString('N')
& docker compose exec -T postgres psql -U gallery -d gallery -v ON_ERROR_STOP=1 -c "CREATE DATABASE $databaseName" | Out-Null
if ($LASTEXITCODE -ne 0) { throw 'Could not create the isolated integration-test database.' }

try {
  $env:TEST_DATABASE_URL = 'postgres://gallery:gallery@localhost:5432/{0}?sslmode=disable' -f $databaseName
  $env:TEST_MINIO_ENDPOINT = if ($env:MINIO_API_HOST) { $env:MINIO_API_HOST } else { 'localhost:9000' }
  $env:TEST_MINIO_BUCKET = if ($env:MINIO_BUCKET) { $env:MINIO_BUCKET } else { 'gallery-media' }
  $env:TEST_MINIO_ACCESS_KEY = if ($env:MINIO_ACCESS_KEY) { $env:MINIO_ACCESS_KEY } else { 'gallery-local' }
  $env:TEST_MINIO_SECRET_KEY = if ($env:MINIO_SECRET_KEY) { $env:MINIO_SECRET_KEY } else { 'gallery-local-secret' }
  $env:TEST_MINIO_USE_SSL = 'false'

  # PostgreSQL test packages intentionally reset their own fixtures. Run test
  # packages serially while they share this one disposable database.
  & go test -p 1 -count=1 ./...
  if ($LASTEXITCODE -ne 0) { throw 'Integration test run failed.' }
}
finally {
  & docker compose exec -T postgres psql -U gallery -d gallery -v ON_ERROR_STOP=1 -c "DROP DATABASE IF EXISTS $databaseName" | Out-Null
}
