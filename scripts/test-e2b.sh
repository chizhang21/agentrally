#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
go test -race ./orchestrator/internal/e2b ./orchestrator/internal/envd ./orchestrator/internal/execution ./orchestrator/internal/metadata
if [[ -n "${AGENTRALLY_E2B_TEST_POSTGRES_DSN:-}" ]]; then
  go test -race ./orchestrator/internal/e2b -count=1
else
  container="agentrally-e2b-postgres-$$"
  trap 'docker rm -f "$container" >/dev/null 2>&1 || true' EXIT
  docker run -d --name "$container" -e POSTGRES_PASSWORD=local-e2b-fixture-only -p 127.0.0.1::5432 postgres:17.6-alpine >/dev/null
  for attempt in {1..60}; do
    if docker exec "$container" pg_isready -U postgres >/dev/null 2>&1; then break; fi
    sleep 1
  done
  port=$(docker port "$container" 5432/tcp | sed 's/127.0.0.1://')
  AGENTRALLY_E2B_TEST_POSTGRES_DSN="postgres://postgres:local-e2b-fixture-only@127.0.0.1:$port/postgres?sslmode=disable" \
    go test -race ./orchestrator/internal/e2b -count=1 -v
fi
