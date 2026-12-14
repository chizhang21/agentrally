#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
task_gateway_dir=$(mktemp -d)
trap 'rm -rf "$task_gateway_dir"' EXIT
task_gateway_binary=$(python3 - <<'PY'
import hashlib,json,os,platform,urllib.request
from pathlib import Path
pin=json.loads(Path('tests/agentgateway.lock.json').read_text())
if platform.system()!='Linux' or platform.machine() not in ('x86_64','amd64'):
    raise SystemExit('The pinned gateway test binary currently requires Linux amd64')
entry=pin['linux-amd64']
out=Path('.work/tools') / ('agentgateway-v'+pin['version'])
out.parent.mkdir(parents=True,exist_ok=True)
if not out.exists() or hashlib.sha256(out.read_bytes()).hexdigest()!=entry['sha256']:
    data=urllib.request.urlopen(entry['url'],timeout=60).read()
    if hashlib.sha256(data).hexdigest()!=entry['sha256']:
        raise SystemExit('agentgateway release checksum mismatch')
    out.write_bytes(data)
out.chmod(0o755)
print(out.resolve())
PY
)
go build -o "$task_gateway_dir/orchestrator" ./orchestrator/cmd/orchestrator
go build -o "$task_gateway_dir/ui" ./ui/cmd/ui
task_gateway_args=()
if [[ -n "${CHROMIUM:-}" ]]; then task_gateway_args+=(--chromium "$CHROMIUM"); fi
task_gateway_python=("${PYTHON:-python3}")
if [[ -n "${CHROMIUM:-}" && -z "${PYTHON:-}" ]]; then
  task_gateway_python=(uv run --project ui --locked python)
fi
"${task_gateway_python[@]}" tests/e2e/tool_gateway.py --backend "$task_gateway_dir/orchestrator" \
  --ui "$task_gateway_dir/ui" --agentgateway "$task_gateway_binary" "${task_gateway_args[@]}"
