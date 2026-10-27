#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
# Install pinned tools into an ignored, project-local directory.
export GOBIN="$PWD/.work/e2b-tools"
mkdir -p "$GOBIN"
GOWORK=off go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.10
GOWORK=off go install connectrpc.com/connect/cmd/protoc-gen-connect-go@v1.19.1
export PATH="$GOBIN:$PATH"
python=tests/e2e/e2b_compat/.venv/bin/python
"$python" -m grpc_tools.protoc -I api/compat/e2b/proto \
 --go_out=orchestrator/internal/envdpb --go_opt=paths=source_relative \
 --go_opt=Mprocess/process.proto=agentrally/orchestrator/internal/envdpb/process \
 --go_opt=Mfilesystem/filesystem.proto=agentrally/orchestrator/internal/envdpb/filesystem \
 --connect-go_out=orchestrator/internal/envdpb --connect-go_opt=paths=source_relative \
 --connect-go_opt=Mprocess/process.proto=agentrally/orchestrator/internal/envdpb/process \
 --connect-go_opt=Mfilesystem/filesystem.proto=agentrally/orchestrator/internal/envdpb/filesystem \
 process/process.proto filesystem/filesystem.proto
