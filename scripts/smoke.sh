#!/usr/bin/env sh
set -eu

attempt=1
while [ "$attempt" -le 20 ]; do
  if curl --fail --silent http://localhost:8080/readyz >/dev/null; then
    break
  fi
  attempt=$((attempt + 1))
  sleep 1
done
[ "$attempt" -le 20 ] || { echo "API did not become ready" >&2; exit 1; }

curl --fail --silent http://localhost:8080/healthz >/dev/null
curl --fail --silent 'http://localhost:8080/v1/works?limit=48' | grep -q '"data"'
status=$(curl --silent --output /dev/null --write-out '%{http_code}' http://localhost:8080/v1/works/unknown)
[ "$status" = "404" ] || { echo "unknown work returned $status" >&2; exit 1; }
echo "Smoke checks passed."
