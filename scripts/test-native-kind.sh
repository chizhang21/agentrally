#!/usr/bin/env bash
# Creates and destroys only a uniquely named local cluster with a private kubeconfig.
set -euo pipefail
trap 'printf "Native kind preparation failed at line %s\n" "$LINENO" >&2' ERR
cd "$(dirname "$0")/.."
export GIN_MODE=release
: "${AGENTRALLY_OPERATOR_DIR:?Set AGENTRALLY_OPERATOR_DIR to the selected Operator checkout}"
kind=${KIND:-$PWD/.work/kind-tools/kind}
for tool in "$kind" docker kubectl helm go python3 uv openssl; do command -v "$tool" >/dev/null; done
work=$(mktemp -d /tmp/agentrally-native-kind.XXXXXX)
cluster="agentrally-native-$(date +%s)-$$"
logs="$PWD/.work/native-kind/$cluster"
mkdir -p "$logs"
export KUBECONFIG="$work/kubeconfig"
created=false
postgres=
focused=false
case "${1:-}" in
  --enrollment-only) focused=true; : "${AGENTRALLY_SANDBOX_CRD_DIR:?Provide the agent-sandbox helm/crds directory}" ;;
  "") ;;
  *) echo 'Usage: test-native-kind.sh [--enrollment-only]' >&2; exit 2 ;;
esac
cleanup() {
  result=$?
  trap - EXIT
  if [[ -n "$postgres" ]]; then docker rm -f "$postgres" >/dev/null || true; fi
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
operator_chart=${AGENTRALLY_OPERATOR_CHART:-$AGENTRALLY_OPERATOR_DIR/chart}
connector_image=${AGENTRALLY_CONNECTOR_IMAGE:-agentrally-connector:dev}
if [[ -z "${AGENTRALLY_CONNECTOR_IMAGE:-}" ]]; then
  docker build -f "$AGENTRALLY_OPERATOR_DIR/Containerfile" --target connector -t "$connector_image" "$AGENTRALLY_OPERATOR_DIR"
fi
operator_image=${AGENTRALLY_OPERATOR_IMAGE:-agentrally-operator:dev}
if [[ -z "${AGENTRALLY_OPERATOR_IMAGE:-}" ]]; then docker build -f "$AGENTRALLY_OPERATOR_DIR/Containerfile" -t "$operator_image" "$AGENTRALLY_OPERATOR_DIR"; fi
images=("$operator_image" "$connector_image")
kind_args=()
test_args=()
if [[ -n "${AGENTRALLY_E2E_KUBECAN_CHART:-}" ]]; then
  kubecan_image=${AGENTRALLY_E2E_KUBECAN_IMAGE:-kubecan:dev}
  images+=("$kubecan_image")
  test_args+=(--kubecan)
fi
if ! "$focused"; then
  case "${AGENTRALLY_E2E_CNI:-cilium}" in
    cilium) disable_default_cni=true ;;
    kindnet) disable_default_cni=false ;;
    *) echo 'AGENTRALLY_E2E_CNI must be cilium or kindnet' >&2; exit 2 ;;
  esac
  if [[ -n "${AGENTRALLY_SANDBOX_CHART:-}" ]]; then
    : "${AGENTRALLY_SANDBOX_IMAGE:?Set the tagged local controller image for the selected agent-sandbox chart}"
    images+=("$AGENTRALLY_SANDBOX_IMAGE")
  fi
  runtime_image=${AGENTRALLY_E2E_RUNTIME_IMAGE:-agentrally-envd:dev}
  images+=("$runtime_image")
  kind_args+=(--config "$work/kind.yaml")
  if [[ -z "${AGENTRALLY_E2E_RUNTIME_IMAGE:-}" ]]; then
    docker build -f orchestrator/Containerfile.envd -t "$runtime_image" .
  else
    docker image inspect "$runtime_image" >/dev/null
  fi
  # CRDs are installed after control-plane startup. Recount quotas promptly once
  # discovery learns them; keep real quota admission and readiness checks enabled.
  cat > "$work/kind.yaml" <<YAML
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
networking:
  disableDefaultCNI: $disable_default_cni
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
fi
created=true
# Use the same node and agent-sandbox versions as the selected Operator.
source "$AGENTRALLY_OPERATOR_DIR/tests/e2e/versions.env"
"$kind" create cluster --name "$cluster" --image "$KIND_NODE_BASELINE" --kubeconfig "$KUBECONFIG" "${kind_args[@]}"
connector_gateway=$(docker network inspect kind --format '{{range .IPAM.Config}}{{.Gateway}}{{println}}{{end}}' | grep -Em1 '^[0-9]+\.')
[[ "$connector_gateway" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]] || { printf 'Kind bridge gateway is unavailable\n' >&2; exit 1; }
if ! "$focused" && [[ $disable_default_cni == true ]]; then
  helm install cilium "${AGENTRALLY_CILIUM_CHART:-oci://quay.io/cilium/charts/cilium}" --version 1.20.3 -n kube-system \
   --set ipam.mode=kubernetes --set operator.replicas=1 --set kubeProxyReplacement=false --set socketLB.enabled=false --wait --timeout 6m
fi
kubectl wait --for=condition=Ready node --all --timeout=180s
for image in "${images[@]}"; do
 printf 'Importing local image %s\n' "$image"
 docker image save --platform=linux/amd64 -o "$work/image.tar" "$image"
 "$kind" load image-archive "$work/image.tar" --name "$cluster"
done
if [[ -n "${AGENTRALLY_E2E_KUBECAN_CHART:-}" ]]; then
  helm install kubecan "$AGENTRALLY_E2E_KUBECAN_CHART" -n kubecan-system --create-namespace \
    --set-string image.repository="${kubecan_image%:*}" --set-string image.tag="${kubecan_image##*:}" \
    --set nodeAgent.enabled=false --wait
fi
if "$focused"; then
  # Group reads need real CRDs but do not require the sandbox workload controller.
  kubectl apply --server-side -f "$AGENTRALLY_SANDBOX_CRD_DIR" > "$logs/core-install.log"
  export POSTGRES_PASSWORD
  POSTGRES_PASSWORD=$(openssl rand -hex 20)
  postgres=$(docker run -d --rm --tmpfs /var/lib/postgresql/data -e POSTGRES_PASSWORD -p 127.0.0.1::5432 postgres:17.6-alpine)
  for _ in {1..60}; do
    if docker exec "$postgres" pg_isready -h 127.0.0.1 -U postgres >/dev/null; then break; fi
    sleep 1
  done
  docker exec "$postgres" pg_isready -h 127.0.0.1 -U postgres
  port=$(docker port "$postgres" 5432/tcp)
  export AGENTRALLY_E2E_POSTGRES_DSN="postgres://postgres:$POSTGRES_PASSWORD@$port/postgres?sslmode=disable"
  unset POSTGRES_PASSWORD
  test_args+=(--enrollment-only --postgres-fixture "$postgres")
else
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
  test_args+=(--runtime-image "$runtime_pinned")
  if [[ -n "${AGENTRALLY_SANDBOX_CHART:-}" ]]; then
    helm install agent-sandbox "$AGENTRALLY_SANDBOX_CHART" -n agent-sandbox-system --create-namespace \
      --set namespace.create=false,controller.extensions=true,image.pullPolicy=Never \
      --set-string image.repository="${AGENTRALLY_SANDBOX_IMAGE%:*}" \
      --set-string image.tag="${AGENTRALLY_SANDBOX_IMAGE##*:}" > "$logs/core-install.log"
  else
    python3 - "$work/upstream.yaml" "$SANDBOX_VERSION" "$SANDBOX_SHA256" <<'PY'
import hashlib,sys,urllib.request
u=f'https://github.com/kubernetes-sigs/agent-sandbox/releases/download/{sys.argv[2]}/sandbox-with-extensions.yaml'
data=urllib.request.urlopen(u,timeout=60).read()
assert hashlib.sha256(data).hexdigest()==sys.argv[3]
open(sys.argv[1],'wb').write(data)
PY
    kubectl apply --server-side -f "$work/upstream.yaml" > "$logs/core-install.log"
  fi
  kubectl -n agent-sandbox-system rollout status deployment/agent-sandbox-controller --timeout=240s
fi
helm install agentrally-operator "$operator_chart" -n agentrally-system --create-namespace \
 --set-string connector.image.repository="${connector_image%:*}" --set-string connector.image.tag="${connector_image##*:}" \
 --set-string image.repository="${operator_image%:*}" --set-string image.tag="${operator_image##*:}" --wait --timeout=240s
# Exercise native management through the real Orchestrator/UI and outbound Connector.
go build -o "$work/orchestrator" ./orchestrator/cmd/orchestrator
go build -o "$work/ui" ./ui/cmd/ui
browser_args=()
if [[ -n "${CHROMIUM:-}" ]]; then browser_args+=(--chromium "$CHROMIUM"); fi
uv run --project ui --locked python tests/e2e/native_lifecycle.py \
 --kubeconfig "$KUBECONFIG" "${test_args[@]}" \
 --orchestrator-binary "$work/orchestrator" --ui-binary "$work/ui" \
 --operator-chart "$operator_chart" --connector-gateway "$connector_gateway" \
 --output "$logs" "${browser_args[@]}" 2>&1 | tee "$logs/native-acceptance.log"
