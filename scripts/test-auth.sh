#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
packages=(./orchestrator/internal/auth ./orchestrator/internal/metadata ./orchestrator/internal/connector)
AGENTRALLY_AUTH_TEST_POSTGRES_DSN="" go test -race "${packages[@]}" ./orchestrator/internal/httpapi
if [[ -z "${AGENTRALLY_AUTH_TEST_POSTGRES_DSN:-}" ]]; then
  container="agentrally-auth-postgres-$$"
  trap 'docker rm -f "$container" >/dev/null 2>&1 || true' EXIT
  docker run -d --rm --name "$container" --tmpfs /var/lib/postgresql/data \
    -e POSTGRES_PASSWORD=local-auth-fixture-only -p 127.0.0.1::5432 postgres:17.6-alpine >/dev/null
  for _ in {1..60}; do
    if docker exec "$container" pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1; then break; fi
    sleep 1
  done
  docker exec "$container" pg_isready -h 127.0.0.1 -U postgres
  port=$(docker port "$container" 5432/tcp | sed 's/127.0.0.1://')
  export AGENTRALLY_AUTH_TEST_POSTGRES_DSN="postgres://postgres:local-auth-fixture-only@127.0.0.1:$port/postgres?sslmode=disable"
fi
go test -race -count=1 -v "${packages[@]}"
