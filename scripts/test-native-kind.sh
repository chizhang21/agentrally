#!/usr/bin/env bash
# Creates and destroys only a uniquely named local cluster with a private kubeconfig.
set -euo pipefail
trap 'printf "Native kind preparation failed at line %s\n" "$LINENO" >&2' ERR
cd "$(dirname "$0")/.."
export GIN_MODE=release
: "${AGENTRALLY_OPERATOR_DIR:?Set AGENTRALLY_OPERATOR_DIR to the selected Operator checkout}"
kind=${KIND:-$PWD/.work/kind-tools/kind}
for tool in "$kind" docker kubectl helm go python3 uv; do command -v "$tool" >/dev/null; done
work=$(mktemp -d /tmp/agentrally-native-kind.XXXXXX)
cluster="agentrally-native-$(date +%s)-$$"
logs="$PWD/.work/native-kind/$cluster"
mkdir -p "$logs"
export KUBECONFIG="$work/kubeconfig"
created=false
cleanup() {
  result=$?
  trap - EXIT
  if [[ "$created" == true ]]; then
    if (( result != 0 )); then
      kubectl get pods,agentgroups,agentinstances,events -A -o yaml > "$logs/resources.yaml" 2>&1 || true
      kubectl -n agentrally-system logs deploy/agentrally-operator > "$logs/operator.log" 2>&1 || true
    fi
    "$kind" delete cluster --name "$cluster"
  fi
  rm -rf "$work"
  exit "$result"
}
trap cleanup EXIT
runtime_image=${AGENTRALLY_E2E_RUNTIME_IMAGE:-agentrally-envd:dev}
operator_image=${AGENTRALLY_OPERATOR_IMAGE:-agentrally-operator:dev}
if [[ -z "${AGENTRALLY_OPERATOR_IMAGE:-}" ]]; then docker build -f "$AGENTRALLY_OPERATOR_DIR/Containerfile" -t "$operator_image" "$AGENTRALLY_OPERATOR_DIR"; fi
if [[ -z "${AGENTRALLY_E2E_RUNTIME_IMAGE:-}" ]]; then
  docker build -f orchestrator/Containerfile.envd -t "$runtime_image" .
else
  docker image inspect "$runtime_image" >/dev/null
fi
# CRDs are installed after control-plane startup. Recount quotas promptly once
# discovery learns them; keep real quota admission and readiness checks enabled.
cat > "$work/kind.yaml" <<'YAML'
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
networking:
  disableDefaultCNI: true
nodes:
- role: control-plane
  kubeadmConfigPatches:
  - |
    kind: KubeletConfiguration
    podPidsLimit: 512
  - |
    kind: ClusterConfiguration
    controllerManager:
      extraArgs:
        resource-quota-sync-period: "10s"
YAML
created=true
"$kind" create cluster --name "$cluster" --image 'kindest/node:v1.34.0@sha256:7416a61b42b1662ca6ca89f02028ac133a309a2a30ba309614e8ec94d976dc5a' --kubeconfig "$KUBECONFIG" --config "$work/kind.yaml"
connector_gateway=$(docker network inspect kind --format '{{range .IPAM.Config}}{{.Gateway}}{{println}}{{end}}' | rg -m1 '^[0-9]+\.')
[[ "$connector_gateway" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]] || { printf 'Kind bridge gateway is unavailable\n' >&2; exit 1; }
helm install cilium oci://quay.io/cilium/charts/cilium --version 1.20.3 -n kube-system \
 --set ipam.mode=kubernetes --set operator.replicas=1 --set kubeProxyReplacement=false --set socketLB.enabled=false --wait --timeout 6m
kubectl wait --for=condition=Ready node --all --timeout=180s
for image in "$runtime_image" "$operator_image"; do
 printf 'Importing local image %s\n' "$image"
 docker image save --platform=linux/amd64 -o "$work/image.tar" "$image"
 "$kind" load image-archive "$work/image.tar" --name "$cluster"
done
# Pin the native test runtime to the exact locally imported image digest.
node="$cluster-control-plane"
runtime_import_ref=$runtime_image
if [[ "$runtime_import_ref" != */* ]]; then
 runtime_import_ref="docker.io/library/$runtime_import_ref"
else
 registry_part=${runtime_import_ref%%/*}
 if [[ "$registry_part" != *.* && "$registry_part" != *:* && "$registry_part" != localhost ]]; then
  runtime_import_ref="docker.io/$runtime_import_ref"
 fi
fi
runtime_digest=$(docker exec "$node" ctr -n k8s.io images ls | awk -v image="$runtime_import_ref" '$1==image {print $3}')
[[ "$runtime_digest" == sha256:* ]] || { printf 'Imported runtime digest not found: %s\n' "$runtime_import_ref" >&2; exit 1; }
runtime_repository=${runtime_import_ref%:*}
runtime_pinned="$runtime_repository@$runtime_digest"
docker exec "$node" ctr -n k8s.io images tag --force "$runtime_import_ref" "$runtime_pinned" >/dev/null
python3 - "$work/upstream.yaml" <<'PY'
import hashlib,sys,urllib.request
u='https://github.com/kubernetes-sigs/agent-sandbox/releases/download/v1.0.5/sandbox-with-extensions.yaml'
data=urllib.request.urlopen(u,timeout=60).read()
assert hashlib.sha256(data).hexdigest()=='b150cb058c577c59c42b060ff7f22e31b5311ca80430db98129f1280a0e85970'
open(sys.argv[1],'wb').write(data)
PY
kubectl apply --server-side -f "$work/upstream.yaml" > "$logs/core-install.log"
kubectl -n agent-sandbox-system rollout status deployment/agent-sandbox-controller --timeout=240s
helm install agentrally-operator "$AGENTRALLY_OPERATOR_DIR/chart" -n agentrally-system --create-namespace \
 --set-string image.repository="${operator_image%:*}" --set-string image.tag="${operator_image##*:}" --wait --timeout=240s
# Exercise native management through the real Orchestrator/UI and outbound Connector.
go build -o "$work/orchestrator" ./orchestrator/cmd/orchestrator
go build -o "$work/ui" ./ui/cmd/ui
browser_args=()
if [[ -n "${CHROMIUM:-}" ]]; then browser_args+=(--chromium "$CHROMIUM"); fi
uv run --project ui --locked python tests/e2e/native_lifecycle.py \
 --kubeconfig "$KUBECONFIG" --runtime-image "$runtime_pinned" \
 --orchestrator-binary "$work/orchestrator" --ui-binary "$work/ui" \
 --operator-chart "$AGENTRALLY_OPERATOR_DIR/chart" --connector-gateway "$connector_gateway" \
 --output "$logs" "${browser_args[@]}" 2>&1 | tee "$logs/native-acceptance.log"
