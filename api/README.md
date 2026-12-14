# AgentRally native API

The backend serves the [OpenAPI contract](openapi.json) and interactive `/docs/`.
The console is optional. Account/login/session endpoints remain under `/v1/auth`
and administrator user management under `/v1/users`.

The resource API uses administrator-chosen cluster IDs and native Kubernetes names:

| Route | Behavior |
| --- | --- |
| `GET /v1/clusters` | Configured connection availability; no credentials |
| `GET /v1/clusters/{clusterId}/capabilities` | Administrator view of the current kubecan class inventory and conditions |
| `POST /v1/clusters/{clusterId}/connector-enrollments` | Administrator issues a single-use 15-minute invitation for this cluster; exchange at `POST /internal/connectors/{clusterId}/enroll` using Bearer auth, no body |
| `GET/POST/DELETE /v1/clusters/{clusterId}/connector-tokens[/{tokenId}]` | Administrator token metadata, one-time issue and revocation for the outbound Operator Connector |
| `GET/POST .../agent-groups` | List authorized groups / create native group with Owner grant |
| `GET/PUT/DELETE .../agent-groups/{groupName}` | Read / replace policy / request deletion (Owner) |
| `GET/PUT/DELETE .../members[/{username}]` | Exact-UID platform membership (writes require Owner) |
| `GET/POST .../definitions` | Native AgentDefinition inventory / publication |
| `GET/PUT/DELETE .../definitions/{name}` | Reusable configuration read / replacement / deletion |
| `GET/POST .../instances` | Native AgentInstance inventory / creation |
| `GET/PUT/DELETE .../instances/{name}` | Native resource read / replacement / deletion |
| `GET .../secrets` and `GET .../pvcs` | Existing same-namespace references only; no Secret values |
| `POST .../secrets` | Write-only `{name,type?,data:{key:value}}`; create Opaque or registry Secret, return only reference metadata |
| `DELETE .../secrets/{name}` | Owner requests deletion of a Connector-created Secret with `If-Match`; external Secrets are protected |

Create with `{name, spec}`. Replace with `{resourceVersion, spec}`. Delete with
`If-Match: "resourceVersion"`. Views wrap the native object in `resource`; groups
also carry `role` and the backend membership identity.
Definitions use agentGroupRef, template/container or templateRef, security,
modelProvider and an optional private workspace default. Instances reference a
Definition using definitionRef and optional revision; their remaining fields are
operatingMode, workspace, provisioning, interaction and restartToken.
Workspace selects exactly one of volumeClaimTemplate or existingClaimRef; existing
PVCs belong on Instances and are never adopted/deleted. The built-in templates are
generic, assistant and coding. Refer to the three embedded Operator schemas.
Existing /workloads URLs alias Instances, without old AgentClaim spec conversion.

Writes acknowledge Kubernetes acceptance. Group/instance delete returns 202 for
pending finalizer cleanup, without an Operation. Conflicting versions return 409;
missing preconditions return 428. Cookie writes require X-CSRF-Token and an allowed
Origin. Bearer writes use the login token. The API never retries resource writes.
All execution-cluster reads and writes travel through the Operator's scoped
outbound Connector; the backend has no execution-cluster kubeconfig.

[Native contract](../docs/architecture.md) · [Installation](../docs/installation.md)
