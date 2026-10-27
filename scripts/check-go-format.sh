#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
unformatted=$(find api orchestrator ui -type d \( -name node_modules -o -name .venv \) -prune -o -type f -name '*.go' -print0 | xargs -0 gofmt -l)
if [[ -n "$unformatted" ]]; then
 printf 'Run gofmt on:\n%s\n' "$unformatted" >&2
 exit 1
fi
