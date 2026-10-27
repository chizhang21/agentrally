#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
action=${1:-build}
case "$action" in build|push) ;; *) echo 'Usage: scripts/images.sh build|push' >&2; exit 2;; esac
image_prefix=${AGENTRALLY_IMAGE_PREFIX:-}
if [[ "$action" == push && -z "$image_prefix" ]]; then echo 'Set AGENTRALLY_IMAGE_PREFIX to your registry/namespace before pushing.' >&2; exit 2; fi
image_prefix=${image_prefix%/}
tag=${AGENTRALLY_IMAGE_TAG:-$(sed -n 's/^appVersion: "\(.*\)"/\1/p' charts/agentrally/Chart.yaml)}
for component in orchestrator ui envd; do
  containerfile="$component/Containerfile"
  image_name=agentrally-ui
  [[ "$component" == orchestrator ]] && image_name=agentrally-orchestrator
  if [[ "$component" == envd ]]; then image_name="agentrally-$component"; containerfile="orchestrator/Containerfile.$component"; fi
  image="${image_prefix:+${image_prefix}/}${image_name}:${tag}"
  if [[ "$action" == build ]]; then
    docker build -f "$containerfile" --label org.opencontainers.image.licenses=Apache-2.0 -t "$image" .
  else
    docker push "$image"
  fi
done
