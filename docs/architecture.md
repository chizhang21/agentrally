# Architecture

The operator's current native CRDs are the execution contract. The backend
connects directly to administrator-configured Kubernetes clusters; the console
uses the backend's authenticated public API. Backend and console share a repository
and release; the Operator remains an independently installed component.

## Thin platform scope

AgentRally provides connection, translation, access control and presentation over
the Operator's execution capabilities. The backend and UI must remain useful
without becoming another execution controller.

| Responsibility | Platform scope |
| --- | --- |
| Connection | Administrator-configured cluster access, credential handling, connection health and authorized access to agent endpoints. Cluster selection is explicit; the platform does not schedule workloads across clusters. |
| Translation | Convert console actions and supported external protocols into native Definition/Instance intent; translate native observations into responses. Keep protocol identity, idempotency and recovery metadata where the external contract requires them. |
| Access control | Platform identity, OIDC/password sessions, exact-UID Group grants and optional SDK credentials/request limits. Kubernetes RBAC and Operator policy remain authoritative within the cluster. |
| Presentation | Structured forms, explicit lifecycle actions, summaries and actionable diagnostics derived from native status and conditions. The console has no Kubernetes credentials or independent workload state store. |

Feature placement follows these rules:

- The Operator owns cluster-local allocation, revisions, execution policy,
  prewarming, workspace configuration and lifecycle decisions. It delegates
  Sandbox, Pod and volume lifecycle to agent-sandbox Core/Extensions.
- A native capability is defined and validated in the Operator contract before
  being exposed through the backend and console. Form validation helps users;
  it does not replace Kubernetes validation or Operator acceptance. Edits preserve
  native fields the console does not understand.
- Kubernetes is authoritative for native desired and observed state. SQL holds
  platform identity, grants and required protocol metadata, not a second native
  workload inventory. Accepted writes and observed readiness remain distinct.
- Closing the console or stopping the backend must not stop reconciliation of
  accepted native intent. For example, suspend writes intent, restart requests
  replacement and an execution timeout writes lifecycle policy; the Operator
  and Core perform the work. The platform has no general execution retry queue
  or Pod/PVC maintenance loop.
- Idle suspension belongs to Operator lifecycle policy. An agent or trusted
  protocol adapter may report activity using the supported contract; the
  Operator evaluates it. Console polling and an open browser session are not
  evidence of agent activity. Expose idle controls only when the installed
  Operator contract and a trusted activity producer are available.
- Native management requires no SDK gateway, in-agent execution daemon, message
  broker or separate workflow engine. The UI remains optional. Optional protocol
  execution paths add only the dependencies required by their contract.

## Components

| Component | Runs where | Responsibility |
| --- | --- | --- |
| Orchestrator | Management cluster | Connections, public/native API, identity, grants and protocol translation |
| UI | Management cluster, optional | Static console and authenticated public API proxy |
| AgentRally Operator + agent-sandbox | Each managed cluster | CRD validation, allocation, revisions, Pods, volumes and execution lifecycle |
| `envd` | Local protocol/runtime tests; no platform execution transport | Non-root process and filesystem daemon, listening on 49983; no workload Kubernetes credentials |
| `envdpb` | Compiled into envd and protocol tests | Generated protobuf messages and Connect bindings from the pinned upstream E2B protocol; no separate service or image |
| agentgateway + config sync | Management cluster, optional MCP path | Tool traffic, with platform-generated config and per-request authorization |

`envd` means environment daemon; `envdpb` means its protobuf bindings. There is
no `envdpd` component. The envd daemon owns bounded child processes/files for SDK
execution; the Operator remains responsible for native execution lifecycle.
Generated code comes from `scripts/generate-e2b-proto.sh` and the locked upstream
files in `api/compat/e2b/`; upstream wire service/package names remain unchanged.

`charts/agentrally` installs the platform and optional MCP tool gateway.
AgentRally Operator and agent-sandbox are independently installed in managed
clusters. There is no additional execution-access chart in this repository.

## Domain and ownership

- Cluster: stable administrator-chosen DNS label, display name, mounted
  kubeconfig and optional context. Connections are loaded from `AGENTRALLY_CLUSTERS_FILE`.
  Credentials stay in mounted files, outside SQL, API responses and the browser.
  Only static embedded credentials are accepted; exec/auth-provider plugins and
  insecure TLS are rejected. Changing this file requires a backend restart.
- AgentGroup: cluster-scoped `arally.io/v1alpha1`, native name, immutable
  optional `spec.namespace` (validated by the pinned Operator schema), native quota and NetworkPolicy. Kubernetes owns
  desired state and observations. The backend stores only platform membership,
  bound to the cluster ID and the group's exact Kubernetes UID. Recreating a
  group with the same name never inherits membership.
- AgentDefinition: namespaced reusable configuration in its AgentGroup. Owns
  template/container or templateRef, process security, model provider and an optional
  private workspace default. The Operator publishes immutable revisions.
- AgentInstance: namespaced logical agent referencing a same-Group Definition.
  Owns definitionRef, optional published revision, operatingMode, workspace override,
  interaction, restartToken, lifecycle and provisioning. Its accepted definition
  revision stays pinned until an explicit replacement/change. Updates use
  resourceVersion; deletes use exact UID/resourceVersion preconditions. Core owns
  execution Pods and volumes. Configuration acceptance is distinct from readiness.
- Secret/PVC: existing Kubernetes objects in the managed namespace. The backend
  lists reference metadata only, never Secret values. Secret creation accepts write-only values, stores an Opaque Secret in the group
  namespace, and returns only reference metadata. PVC provisioning and Secret
  rotation use Kubernetes/GitOps; workload specs contain references.
- ClusterCapabilities: read-only native inventory and section conditions. API
  reachability and observed capability configuration do not prove execution.
- Platform user/session: existing password, session revocation, CSRF and origin
  rules remain. Owner/Member grants live in SQL. Administrators can authorize
  existing GitOps groups. Kubernetes RBAC constrains the backend's cluster account.

## Public interfaces

- Existing `/v1/auth/*` and `/v1/users/*` account interfaces.
- `GET /v1/clusters`: configured connection summaries, with per-cluster errors.
- `GET /v1/clusters/{clusterId}/capabilities`: native ClusterCapabilities list.
- `GET/POST /v1/clusters/{clusterId}/agent-groups`.
- `GET/PUT/DELETE /v1/clusters/{clusterId}/agent-groups/{groupName}`.
- `GET/PUT/DELETE .../members[/{username}]`: UID-bound platform grants.
- `GET/POST .../definitions`, `GET/PUT/DELETE .../definitions/{name}`.
- `GET/POST .../instances`, `GET/PUT/DELETE .../instances/{name}`.
  Existing `/workloads` routes alias Instances; they do not accept the removed inline AgentClaim spec.
- `GET .../secrets` and `GET .../pvcs`: metadata/reference inventory.
- `POST .../secrets`: `{name, data: {key: plaintext}}`, authenticated group Member/Owner,
  same namespace/UID ownership checks, create-only, return names/keys, never values.
  Invalid name/key/empty data returns 400/422; existing name returns 409. No SQL
  persistence or body logging. Request values go directly into the native Secret.

Creation takes `{name, spec}`. Replacement takes `{resourceVersion, spec}`;
deletion requires `If-Match: <resourceVersion>`. Successful writes acknowledge
Kubernetes acceptance, not controller completion. Read responses preserve the
native resource inside a `resource` envelope; group responses include the role
and the SQL membership identity. Members cannot change group policy or grants.

## Resource flow

```mermaid
flowchart LR
    UI[Console or API client] --> Backend[Authentication and UID-bound authorization]
    Backend --> Kubernetes[Kubernetes API: CRs and references]
    Kubernetes --> Operator[AgentRally Operator: group and workload reconciliation]
    Operator --> Core[agent-sandbox Core: Sandbox and Pod lifecycle]
    Backend --> SQL[SQL: users, sessions and group grants]
```

Status flows back through Kubernetes live reads. The backend owns account and
access management; the operator owns cluster-local reconciliation. Optional
operator outbound transport is independent of this backend's direct-cluster API.
The backend does not implement its connector protocol.

Native schemas in `api/schemas` are versioned snapshots of Operator CRDs;
Kubernetes performs strict spec validation. Read-only discovery is advisory:
configured RuntimeClass, CSI or NetworkPolicy does not prove enforcement.

## Experimental E2B adapter

The E2B protocol adapter, envd runtime, native ownership checks and SQL metadata
remain in source. The adapter's internal `execution.Transport` boundary has no
production implementation or installation configuration in this release. E2B
cannot be enabled: startup and Helm validation reject attempted enablement, and
SDK admission/activation/key issuance are closed while execution is disabled.
No Connector stream implementation or alternative transport is implied.

Native management remains independent of SDK execution. SQL retains UID-bound
bindings, hashed credentials/grants, sandbox aliases and owned-operation records.
Existing bindings can be inspected, credentials revoked and eligible bindings
retired. The existing recovery/cleanup loop remains restricted to its owned SDK
operations/resources. It never becomes a controller for unrelated native agents.
Removing an execution transport does not drop metadata or rename/delete native
workloads. Kubernetes and the Operator continue enforcing accepted lifecycle intent.

The envd process/file service and generated `envdpb` bindings are still verified
against the pinned SDKs locally. Those checks establish protocol/runtime behavior,
not a deployed E2B service. Any future transport must re-establish exact native
execution identity, authorization/revocation, bounded streaming and network/PIDs
qualification before SDK admission is restored.

## Optional tool gateway

The optional tool gateway uses upstream agentgateway for MCP
tool discovery and invocation.
AgentRally owns its target configuration, exact-UID Group authorization and
hashed calling keys. A default-off deployment synchronizes private configuration
into memory; tool traffic goes directly through agentgateway. The Operator's
execution responsibilities and native installation dependencies do not change.

## Operator compatibility


Use an explicit checkout of the Operator release being integrated:

```sh
make sync-operator-schemas AGENTRALLY_OPERATOR_DIR=/path/to/agentrally-operator
make contract AGENTRALLY_OPERATOR_DIR=/path/to/agentrally-operator
```

Synchronization renders the Operator's Helm chart, selects the served
`arally.io/v1alpha1` schema of each of the four CRDs, and updates native snapshots
and OpenAPI. Contract checks compare those same rendered schemas. No Operator Go
module is linked into the backend. The cross-repository CI workflow accepts an
explicit Operator repository and commit/tag.

The backend reads `AgentGroup.status.namespace` before namespaced operations,
then verifies the Namespace's controller owner against the group's exact UID.
It waits for the Operator to report a namespace rather than deriving its name.
The optional spec.namespace remains immutable, including whether it was supplied.

The console edits template/container or templateRef in Definitions and definitionRef
and execution-specific overrides in Instances. Operating mode has no form selector;
create-only, start, suspend and resume express intent. Configuration edits preserve
mode and native fields. Explicit restartToken requests execution replacement. It does not implement allocation or restart reconciliation.
The optional outbound Connector currently relays the four AgentRally CRs;
namespace ownership and Secret/PVC operations still require direct cluster access.
Supporting isolated clusters therefore requires a separate transport design for
these operations before replacing the existing connection path.

Contract, unit and browser-fixture checks establish source compatibility. Release
validation must additionally exercise creation, Secret references, configuration
application, restart, suspend/resume and deletion against the selected Operator
in a Kubernetes cluster.

See [API](../api/README.md), [installation](installation.md) and
[workload usage](usage.md).

## Compatibility names

Source modules, images, binaries, environment configuration and release artifacts
use `agentrally` / `AGENTRALLY`. The native API group stays `arally.io`, including
CRD names, quota resource names, annotations and ownership identities.

The exact Operator revision in `tests/operator.lock.json` also requires an
`arally-` prefix for explicit Group namespaces and injects `ARALLY_MODEL_NAME`,
`ARALLY_WORKSPACE_PATH` and the `arally-workspace` volume/status key. These are
versioned execution-contract names, rather than product labels. Keep the schema
snapshots unchanged until the Operator pin is upgraded and integration tests pass.
The UI recognizes both old/new workspace keys and reserves both generations of
injected environment names. Existing native namespace names are always read from
status, never derived or renamed.

Installed Helm releases, workload selectors, external Secret/PVC names and database
filenames may contain an earlier name. Preserve those identities explicitly
using the [upgrade procedure](installation.md#metadata-and-upgrades). Repository
cleanup does not rename resources or rewrite Git history.
