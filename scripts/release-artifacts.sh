#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
root_dir=$PWD
version=$(sed -n 's/^appVersion: "\(.*\)"/\1/p' charts/agentrally/Chart.yaml)
release_dir="$root_dir/dist/agentrally/$version"
rm -rf "$release_dir/bin" "$release_dir/charts" "$release_dir/modules"
mkdir -p "$release_dir/bin" "$release_dir/charts" "$release_dir/modules"
AGENTRALLY_LICENSE_OUTPUT_DIR="$release_dir/licenses" bash scripts/licenses.sh
for component in orchestrator ui envd; do
  module=$component
  binary=agentrally-ui
  package=./cmd/ui
  if [[ "$component" == orchestrator ]]; then binary=agentrally-orchestrator; package=./cmd/orchestrator; fi
  if [[ "$component" == envd ]]; then module=orchestrator; binary="agentrally-$component"; package="./cmd/$component"; fi
  (cd "$module"; GOWORK=off CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags='-w' -o "$release_dir/bin/$binary" "$package"; GOWORK=off go list -m -json all > "$release_dir/modules/$component.json")
done
helm package charts/agentrally -d "$release_dir/charts"
for binary in "$release_dir"/bin/*; do govulncheck -mode=binary "$binary"; done
cp LICENSE NOTICE THIRD_PARTY.md SUPPORT.md "$release_dir/"
(cd "$release_dir"; find bin charts licenses modules -type f -print0 | sort -z | xargs -0 sha256sum > SHA256SUMS)
