#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
python3 - <<'PY'
import hashlib,json,pathlib
base=pathlib.Path('api/compat/e2b')
lock=json.loads((base/'source-lock.json').read_text())
for path,expected in lock['files'].items():
    actual=hashlib.sha256((base/path).read_bytes()).hexdigest()
    if actual!=expected:raise SystemExit('Pinned E2B source drift: '+path)
print('Pinned E2B protocol checksums verified')
PY
suite=tests/e2e/e2b_compat
if [[ ! -x "$suite/.venv/bin/python" ]]; then uv venv "$suite/.venv" --python 3.11; fi
uv pip sync --python "$suite/.venv/bin/python" "$suite/requirements.lock" --quiet
npm ci --prefix "$suite/js" --no-audit --no-fund
AGENTRALLY_E2B_SDK_TEST=1 go test ./orchestrator/internal/envd -run 'TestPinnedSDKs' -count=1 -v
