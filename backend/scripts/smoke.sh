#!/usr/bin/env sh
set -eu

attempt=1
api_port="${API_PORT:-8080}"
minio_port="${MINIO_API_PORT:-9000}"
while [ "$attempt" -le 20 ]; do
  if curl --fail --silent "http://localhost:${api_port}/readyz" >/dev/null; then
    break
  fi
  attempt=$((attempt + 1))
  sleep 1
done
[ "$attempt" -le 20 ] || { echo "API did not become ready" >&2; exit 1; }

attempt=1
while [ "$attempt" -le 20 ]; do
  if curl --fail --silent "http://localhost:${minio_port}/minio/health/live" >/dev/null; then
    break
  fi
  attempt=$((attempt + 1))
  sleep 1
done
[ "$attempt" -le 20 ] || { echo "MinIO did not become ready" >&2; exit 1; }

curl --fail --silent "http://localhost:${api_port}/healthz" >/dev/null
curl --fail --silent "http://localhost:${api_port}/v1/works?limit=48" | grep -q '"data"'
status=$(curl --silent --output /dev/null --write-out '%{http_code}' "http://localhost:${api_port}/v1/works/unknown")
[ "$status" = "404" ] || { echo "unknown work returned $status" >&2; exit 1; }
status=$(curl --silent --output /dev/null --write-out '%{http_code}' --request POST "http://localhost:${api_port}/v1/works")
[ "$status" = "405" ] || { echo "public write endpoint returned $status" >&2; exit 1; }
echo "Smoke checks passed."
