#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
command -v go-licenses >/dev/null
root_dir=$PWD
output_dir=${AGENTRALLY_LICENSE_OUTPUT_DIR:-"$root_dir/dist/licenses"}
mkdir -p "$output_dir"
output_dir=$(cd "$output_dir" && pwd)
# Remove the attribution artifact for the retired component.
rm -rf "$output_dir/execution-gateway" "$output_dir/execution-gateway.csv"
for component in orchestrator ui envd; do
  module=$component
  package=./cmd/ui
  [[ "$component" == orchestrator ]] && package=./cmd/orchestrator
  if [[ "$component" == envd ]]; then module=orchestrator; package="./cmd/$component"; fi
  mkdir -p "$(dirname "$output_dir/$component")"
  rm -rf "$output_dir/$component"
  (cd "$module"; GOWORK=off go-licenses report "$package" --ignore=agentrally/ > "$output_dir/$component.csv"; GOWORK=off go-licenses save "$package" --ignore=agentrally/ --save_path="$output_dir/$component")
  mkdir -p "$output_dir/$component"
done
cp LICENSE NOTICE THIRD_PARTY.md "$output_dir/"
cp "$(go env GOROOT)/LICENSE" "$output_dir/Go-LICENSE"

cp api/compat/e2b/*LICENSE* "$output_dir/"
