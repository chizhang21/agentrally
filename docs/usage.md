# Usage

An **AgentDefinition** describes reusable configuration. An **AgentInstance** is
an independent logical agent created from a definition; its execution can be
paused, resumed or replaced without changing the Instance identity. Applications
own conversations and business protocols. AgentRally imposes no mandatory chat API.

Choose a configured cluster and AgentGroup. The Group supplies its namespace,
quota and policies. The backend uses `status.namespace`, verifies the Group owner
reference or the persistent Group's pinned `status.namespaceUID`, and checks membership.

## Define, then instantiate

Use **Agent templates → Create Agent template**, select a cluster and Group, and
create a definition with a built-in
`generic`, `assistant` or `coding` template and `container.image`. Structured fields
cover command/arguments, resources, RuntimeClass, ports, environment variables,
Secret references, model provider and a private Workspace default. Advanced Pod
settings and sidecars belong in a referenced native SandboxTemplate using
`templateRef.name`; built-in `container` settings are absent for that source.

Definitions publish immutable `status.currentRevision` values. Editing a definition
publishes another revision without silently reconfiguring existing Instances.

Use **Agents → Create Agent**, or create an Agent from its template detail page.
Optionally select a published revision hash; otherwise the Operator selects the
latest published revision on initial allocation and preserves it across restarts.
`status.definition` records the accepted Definition name, UID and revision.

Create normally starts the instance. **Create without starting** saves it with
`operatingMode: Suspended` and allocates no execution. The detail page offers
**Start** for an unallocated instance, **Suspend** for a running instance and
**Resume** for a paused execution. There is no operating-mode dropdown in either
configuration editor. Editing an existing Instance preserves its running intent.
Status distinguishes not started, starting, running, suspending, suspended,
resuming, not ready and expired. A requested change is not controller completion.

Use **More actions → Restart** to replace execution while keeping its accepted
template revision. **Upgrade template** appears when a newer published revision
is available; it explicitly submits that revision and a new restart token together.
Persistent workspaces pin their initial revision and cannot currently be upgraded.
Editing the image/environment happens in the template. Replacing execution can
interrupt application work and replace execution-private PVCs.

The forms preserve native settings they do not expose: probes, envFrom, security,
resource extensions, PVC snapshot sources, lifecycle, provisioning, interaction
and restartToken in their respective resource. Unchanged saves preserve omitted
defaults and existing native fields. Saving configuration never resets operatingMode.

## Workspace sources and retention

Definitions can provide a default private Workspace. Instances offer these choices:

| Choice | Native spec | Lifetime |
| --- | --- | --- |
| Use definition default | Instance omits workspace | Uses the accepted definition revision's default |
| Private workspace | `workspace.volumeClaimTemplate` | Core creates a PVC per Sandbox, including warm execution |
| Existing PVC (retained) | `workspace.existingClaimRef.name` | External same-namespace PVC; Operator pins UID and never adopts/deletes it |
| Retained workspace (preview) | `workspace.persistence` and `volumeClaimTemplate` | Operator creates a protected workspace record and PVC, retained independently of execution |

Retained workspaces require **Allow retained workspaces** when creating the Group
(`spec.persistentWorkspaces`). Select persistence when creating the Agent; its
workspace settings then become immutable. Recovery and automatic cleanup are
unavailable. `retentionSeconds`, including zero, does not start a cleanup countdown.
Deletion can leave retained workspace records that block Group/template removal.

Private storage fields include positive Kubernetes capacity (for example `10Gi`),
StorageClass, access mode, mount path and read-only access. The allocated PVC comes from the Operator
workspace entry in `status.volumeClaims`; external binding is
also recorded in `status.workspace`. The current Definition's storage defaults
must not be presented as the actual configuration of an older accepted revision.
Custom SandboxTemplate mounts remain managed by that template.

Suspend removes the Pod but retains the same Sandbox/volume; resume starts a new
process. This does not preserve process RAM. Restart, expiry or deletion can
remove execution-private PVCs. External PVC identity remains bound across execution
changes; select retained storage for a resident agent that needs files/history to
survive replacement, and configure the application's actual state directory there.
A bound external reference is not a volume migration operation.

An external PVC must exist in the Group namespace and must not be owned by an
execution. PVC creation and storage administration stay in Kubernetes/GitOps;
the backend only lists PVC metadata. Secret creation is available as a write-only
Group operation, also available inline from a template's environment-variable
editor without losing the draft. Owners can delete a Connector-created Secret
after updating workload references; external Secrets cannot be deleted here.
Select Secret name/key for credentials; the console never reveals stored Secret
values. Built-in environment settings use `container.env` and
`container.envFrom`. `modelProvider` injects the endpoint, model name and API-key reference.
Injected names follow the installed Operator contract; see
[compatibility names](architecture.md#compatibility-names).

## Prewarming

Under the template's **Prewarming** section, request warm capacity for stateless
applications with a readiness check and no PVC workspace. HTTP and TCP readiness
checks have structured editors; other existing checks remain preserved.
**Edit group policy → Prewarming** sets the per-pool cap and optional total budget.
Warm Agents consume resources and may use credentials before assignment. The detail
page separates requested, allocated and ready capacity; stale observations remain unknown.

## Observations and lifecycle

`ConfigurationAccepted` reports accepted configuration, `ConfigurationApplied`
reports whether the current Pod matches it, and `Available` reports current health.
Check condition observedGeneration against metadata.generation; stale observations
remain Unknown. Accepted Definition revision and desired/applied execution revisions
are distinct values. Core's Service and optional HTTPRoute/OpenShiftRoute interaction
URL expose the application; an accepted route does not prove connectivity or auth.

`lifecycle.shutdownTime` is an absolute deadline, not an idle timer.
`ttlSecondsAfterFinished` starts at confirmed execution completion. `Retain` retains
the Instance and diagnostics after execution cleanup; it does not promise to retain
a private PVC. Expiry is terminal until explicitly replaced with a valid deadline.
Automatic idle suspension and business request-driven wake are not implemented.

Delete referencing Instances before deleting their Definition; the Operator prevents
removing an in-use Definition. Group deletion follows the Operator's resource cleanup
and ownership protections. The backend uses resourceVersion on updates and UID plus
resourceVersion preconditions on deletes, without replaying writes.

## Console navigation

**Agent Groups** lists groups across configured clusters. Each Cluster provides
Overview, AgentGroups, AgentDefinitions, AgentInstances, Capabilities and Events.
The Overview shows summary counts and state distribution; resource lists belong
in their tabs. Partial inventory is explicit. Instance rows link to their Group
and Definition, keeping same-named resources in different Groups distinct.
The global Overview highlights current problems rather than duplicating the cluster
list. Agent lists provide status and Group filters that compose with name search.
Technical details and secondary actions are expandable. Background refresh preserves
expanded sections; temporary outages retain a clearly marked snapshot and disable
changes. Authorization failures clear protected content.

**Settings** groups installation information, identity and administrator-only user
management. Tool gateway navigation appears when enabled; disabled SDK access has
no sidebar entry. Invocation and Run history are not available in this installation;
they require the Connector invocation transport and Orchestrator Run APIs described
in the [backlog](backlogs.md). No enabled invocation controls are shown prematurely.

Capabilities shows structured RuntimeClass and StorageClass observations. Events
shows latest discovery condition transitions with time/source/reason/message;
this is a current snapshot, not a complete Kubernetes Event history.

## Accounts and access

Administrators configure cluster IDs during installation and issue outbound
Connector tokens on each cluster's Overview page. Identity providers are configured
at installation. In **Settings → Identity and sign-in**, inspect password, registration
and OIDC status. The SSO button appears only when an OIDC provider is configured
and initializes successfully. Local bootstrap administrators remain available.
External issuer/subject identities become ordinary accounts; matching email names
do not merge accounts or grant Group access. Signing out revokes the platform
session; it does not sign out of the identity provider.

An AgentGroup Owner manages policy, membership and deletion. A Member manages
Definitions/Instances and reference metadata. Administrators can grant access to
GitOps-created Groups. Grants bind the exact Kubernetes Group UID: recreating the
same name requires new grants. Native writes still require Kubernetes RBAC and
admission. Account settings contain password and language preferences.

## Tools and calling keys

Open **Tool gateway**, select a Group and configure remote
Streamable HTTP MCP sources. Owners manage sources and keys; Members can read
configuration. Only installation-approved HTTP(S) origins are accepted.

1. Add a source URL and optionally enter a Bearer or X-API-Key service credential.
   The Orchestrator encrypts it in management-side storage and shows it only at
   entry. Leave the value blank to retain the current credential when editing.
2. Test discovery, review tool names/descriptions and select an explicit allowlist.
   An empty list exposes no tools. Tool names use the source prefix.
3. Enable the gateway and issue a calling key for an active Group principal.
   Copy it once; the platform stores only its hash. Keys default to 30 days and
   support an expiry of up to 366 days.
4. Configure the client's displayed MCP endpoint with
   `Authorization: Bearer <calling-key>`. Browser management sessions do not
   authorize MCP requests.

Each request checks current membership, account/key state, native Group/Namespace
UIDs and the management credential's exact Group and origin binding. Recreated objects require explicit rebinding; old
keys do not inherit access. Configuration refreshes every five seconds and older
versions fail closed. Revocation denies subsequent requests; running calls may
complete. Calls are not retried. Current activity counters reset on gateway
restart and cover one gateway replica. Errors count HTTP failures, rather than
tool-level `isError` results. Arguments/results/credentials are not configured as
access-log fields.

This profile provides tool discovery/invocation with explicit allowlists. Prompts,
resources, asynchronous tasks, OpenAPI conversion, user-delegated OAuth, model
routing and semantic search are outside its scope.

## E2B access

E2B execution is unavailable in this release. There is no installed execution
transport, SDK sandbox admission, command execution or file access. The retained
adapter and envd code are covered by local development tests; they are not an
installation option and must not be presented as a working SDK endpoint.

The **Connections → SDK access** page reports this state. Administrators can
inspect existing bindings, template mappings, limits and key metadata; revoke
keys; drain or disable bindings; and retire bindings that have no remaining
sandboxes. New bindings, activation and key issuance are rejected while execution
access is disabled. Existing metadata is retained for cleanup and compatibility.
Native Definitions/Instances, workspaces, lifecycle controls and MCP tools remain
available through their normal interfaces.

See [installation and recovery](installation.md), [architecture](architecture.md)
and the [API contract](../api/README.md).
