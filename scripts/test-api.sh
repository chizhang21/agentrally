#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
task_dir=$(mktemp -d)
trap 'rm -rf "$task_dir"' EXIT
go build -o "$task_dir/orchestrator" ./orchestrator/cmd/orchestrator
python3 tests/e2e/api_documentation.py --orchestrator-binary "$task_dir/orchestrator"
go build -o "$task_dir/ui" ./ui/cmd/ui
python3 tests/e2e/platform_proxy.py --orchestrator-binary "$task_dir/orchestrator" --ui-binary "$task_dir/ui"
