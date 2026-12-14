# Architecture

The Operator's current native CRDs and outbound Connector are the execution
contract. The backend accepts authenticated Operator connections and uses them
for scoped management requests; the console uses the backend's public API. Backend and console
share a repository and release; the Operator remains independently installed.

## Thin platform scope

AgentRally provides connection, translation, access control and presentation over
the Operator's execution capabilities. The backend and UI must remain useful
without becoming another execution controller.

| Responsibility | Platform scope |
| --- | --- |
| Connection | Authenticate Operator Connector sessions, report connection health and authorize access to agent endpoints. Cluster selection is explicit; the platform does not schedule workloads across clusters. |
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
  accepted native intent. The platform writes suspend or restart intent.
  The Operator and Core perform the work. The platform has no general execution retry queue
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

- Cluster: stable administrator-chosen DNS label and display name loaded from
  `AGENTRALLY_CLUSTERS_FILE`. The Operator polls outbound with a cluster-bound
  runtime bearer token. New Connectors can exchange a 15-minute single-use invitation
  for the runtime credential. An active credential blocks replacement enrollment.
  The backend stores only credential hashes. Administrators can revoke a runtime
  credential without removing the workloads. Changing configured cluster identities requires a backend restart.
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
  interaction, restartToken and provisioning. Its accepted definition
  revision survives restart; an upgrade explicitly selects a revision and restart token.
  Restarts preserve the Sandbox and PVC identities. Updates use
  resourceVersion; deletes use exact UID/resourceVersion preconditions. Core owns
  execution Pods and volumes. Configuration acceptance is distinct from readiness.
- Secret/PVC: existing Kubernetes objects in the managed namespace. The Connector
  returns reference metadata only, never Secret values. Secret creation accepts
  write-only values in the Group namespace; Owner deletion requires the matching
  creation operation and exact UID/resourceVersion. PVC provisioning follows the native
  workspace contract; workload specs contain references.
- Optional kubecan discovery. Administrators can read the class inventory and conditions.
  The backend follows the current summary's page references and returns only the console fields.
  Discovery availability is independent of Connector health.
- Platform user/session: existing password, session revocation, CSRF and origin
  rules remain. Owner/Member grants live in SQL. Administrators can authorize
  existing GitOps groups. Kubernetes RBAC constrains the Operator Connector worker.

## Public interfaces

- `POST /v1/clusters/{clusterId}/connector-enrollments` issues one invitation for a configured cluster. Only a platform administrator may issue one.
- `GET/POST /v1/clusters/{clusterId}/connector-tokens` lists credential metadata or issues a runtime token for manual rotation. Use `DELETE .../connector-tokens/{tokenId}` to revoke it.
- Existing `/v1/auth/*` and `/v1/users/*` account interfaces.
- `GET /v1/clusters`: configured connection summaries, with per-cluster errors.
- `GET /v1/clusters/{clusterId}/capabilities`: administrator view of kubecan RuntimeClasses, StorageClasses and conditions.
- `GET/POST /v1/clusters/{clusterId}/agent-groups`.
- `GET/PUT/DELETE /v1/clusters/{clusterId}/agent-groups/{groupName}`.
- `GET/PUT/DELETE .../members[/{username}]`: UID-bound platform grants.
- `GET/POST .../definitions`, `GET/PUT/DELETE .../definitions/{name}`.
- `GET/POST .../instances`, `GET/PUT/DELETE .../instances/{name}`.
  Existing `/workloads` routes alias Instances; they do not accept the removed inline AgentClaim spec.
- `GET .../secrets` and `GET .../pvcs`: metadata/reference inventory.
- `POST .../secrets`: `{name, type?, data: {key: plaintext}}`, authenticated group Member/Owner,
  same namespace/UID ownership checks, create-only, return names/keys, never values.
  Invalid name/key/empty data returns 400/422; existing name returns 409. Values
  are not stored in SQL or logs; creation operation metadata is retained.
- `DELETE .../secrets/{name}`: Owner only, with `If-Match`, exact Secret UID and
  a matching Connector creation record. External Secrets are not deletable.

Creation takes `{name, spec}`. Replacement takes `{resourceVersion, spec}`;
deletion requires `If-Match: <resourceVersion>`. Successful writes acknowledge
Kubernetes acceptance, not controller completion. Read responses preserve the
native resource inside a `resource` envelope; group responses include the role
and the SQL membership identity. Members cannot change group policy or grants.

## Resource flow

```mermaid
flowchart LR
    UI[Console or API client] --> Backend[Authentication and UID-bound authorization]
    Connector[Operator Connector] -->|Outbound HTTPS poll and response| Backend
    Connector --> Kubernetes[Kubernetes API: CRs and references]
    Kubernetes --> Operator[AgentRally Operator: group and workload reconciliation]
    Operator --> Core[agent-sandbox Core: Sandbox and Pod lifecycle]
    Backend --> SQL[SQL: users, sessions and group grants]
```

Status flows back through Connector reads of Kubernetes state. The backend owns
account and access management; the Operator owns cluster-local reconciliation.
The backend never opens an execution-cluster Kubernetes connection.

The Connector exchanges an invitation at `POST /internal/connectors/{clusterId}/enroll`.
It then polls `GET .../requests` and returns results to `POST .../responses`.
The backend stores credential hashes and operation states in SQL.
The poll, pending payloads and waiting callers live in one backend process.
PostgreSQL does not share those sessions across processes.
Run one backend replica and allow Connectors to reconnect after a restart.
If a write was delivered and its response was lost, read the resource before retrying.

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
make check-operator-contract AGENTRALLY_OPERATOR_DIR=/path/to/agentrally-operator
```

Synchronization renders the Operator's Helm chart, selects the served
`arally.io/v1alpha1` schema of each of the three CRDs, and updates native snapshots
and OpenAPI. Contract checks compare those same rendered schemas. No Operator Go
module is linked into the backend. The cross-repository CI workflow accepts an
explicit Operator repository and commit/tag.

The backend reads `AgentGroup.status.namespace` before namespaced operations,
then requests a Connector-verified Namespace identity bound to the Group UID.
The backend waits for the Operator to report the namespace.
The pinned AgentGroup schema does not expose `spec.persistentWorkspaces` or `status.namespaceUID`.
Workspace persistence is configured on Definitions and Instances.
The optional spec.namespace remains immutable, including whether it was supplied.

The console edits template/container or templateRef in Definitions and definitionRef
and execution-specific overrides in Instances. Operating mode has no form selector;
create-only, start, suspend and resume express intent. Configuration edits preserve
mode and native fields. A new restartToken requests Pod replacement. It does not implement allocation or restart reconciliation.
The Orchestrator communicates with each Operator only through its outbound
Connector. Scoped CR management, Secret metadata/create/delete and PVC reference
reads follow the Operator's restricted management contract. Invocation remains a
separate, preview-only capability and is not advertised as production execution.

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

The Operator revision in `tests/operator.lock.json` requires an `agentrally-`
prefix for explicit Group namespaces and uses `AGENTRALLY_MODEL_NAME`,
`AGENTRALLY_WORKSPACE_PATH` and the `agentrally-workspace` volume/status key.
Schema snapshots cover AgentGroup, AgentDefinition and AgentInstance. The UI
reads namespace names from Operator status and does not derive them from Group names.

Installed Helm releases, workload selectors, external Secret/PVC names and database
filenames may contain an earlier name. Preserve those identities explicitly
using the [upgrade procedure](installation.md#metadata-and-upgrades). Repository
cleanup does not rename resources or rewrite Git history.
