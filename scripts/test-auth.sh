#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
go test -race ./orchestrator/internal/auth ./orchestrator/internal/metadata ./orchestrator/internal/httpapi
if [[ -n "${AGENTRALLY_AUTH_TEST_POSTGRES_DSN:-}" ]]; then
  go test -race ./orchestrator/internal/auth -count=1
else
  container="agentrally-auth-postgres-$$"
  trap 'docker rm -f "$container" >/dev/null 2>&1 || true' EXIT
  docker run -d --name "$container" -e POSTGRES_PASSWORD=local-auth-fixture-only -p 127.0.0.1::5432 postgres:17.6-alpine >/dev/null
  for attempt in {1..60}; do
    if docker exec "$container" pg_isready -U postgres >/dev/null 2>&1; then break; fi
    sleep 1
  done
  port=$(docker port "$container" 5432/tcp | sed 's/127.0.0.1://')
  AGENTRALLY_AUTH_TEST_POSTGRES_DSN="postgres://postgres:local-auth-fixture-only@127.0.0.1:$port/postgres?sslmode=disable" \
    go test -race ./orchestrator/internal/auth -count=1 -v
fi
