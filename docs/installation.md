# Installation

Install the standalone AgentRally Operator and agent-sandbox Core and Extensions in each managed cluster.
The optional Connector connects outbound to the Orchestrator over HTTPS.
The backend and UI can run in a separate cluster without execution-cluster kubeconfig or RBAC.

The candidate Operator source revision is recorded in
[the compatibility pin](../tests/operator.lock.json). Install that revision when
reproducing platform validation; PR and release workflows verify its CRD contract
and execution lifecycle. A different Operator revision requires a fresh contract
and integration run.

| Local verification input | Scope |
| --- | --- |
| Operator source pinned in `tests/operator.lock.json` | Native CRD schemas and the outbound management protocol |
| Local Operator chart `0.0.7-rc.2` | Enrollment, retained runtime Secret, pause and resume |
| agent-sandbox `v1.0.11` | Sandbox and PVC lifecycle |
| Optional kubecan `v0.0.1` | Class discovery |

The candidate chart is local. For local testing, use its archive directly in the Operator Helm command.
Keep `backend.connectorOperatorChartVersion` empty until the corresponding chart is available in your registry.

## Build and deploy

For a private registry, build the images using `AGENTRALLY_IMAGE_PREFIX=YOUR_REGISTRY/YOUR_NAMESPACE make images`.
Make both images available to the management cluster before installing.
Use a small override file for your image repositories and exact console origin.
Add public cluster identities when connecting managed clusters.

```yaml
# values.local.yaml
backend:
  image:
    repository: registry.example.com/team/agentrally-orchestrator
  auth:
    publicURL: https://console.example.com
ui:
  image:
    repository: registry.example.com/team/agentrally-ui
```

```sh
helm upgrade --install agentrally ./charts/agentrally \
  -n agentrally-system --create-namespace -f values.local.yaml
```

Both images use the chart's appVersion. For custom tags set `backend.image.tag` and `ui.image.tag`.
Include your storage file on every upgrade, or use `--reset-then-reuse-values` to preserve explicit overrides.

### Backend metadata storage

| Use case | Add to the Helm command | What survives a Pod replacement |
| --- | --- | --- |
| Single backend, SQLite | No extra flags | Metadata on a retained 1 GiB PVC. Requires a suitable default StorageClass. |
| Existing SQLite volume | `--set backend.storage.sqlite.persistence.existingClaim=NAME` | Metadata on your own PVC |
| Disposable demo | [`-f examples/values/ephemeral.yaml`](../examples/values/ephemeral.yaml) | The backend starts with an empty database. |
| External PostgreSQL | [`-f examples/values/postgresql.yaml`](../examples/values/postgresql.yaml) | Metadata in your own database. No backend PVC. |

SQLite requires one backend replica and storage compatible with SQLite WAL. Avoid NFS.
For PostgreSQL, provision the database and create the referenced Secret with a `dsn` key in the release namespace.
Preserve the credential encryption key with database backups.

The demo uses `emptyDir`. Replacing the backend Pod, including during upgrades, loses accounts, permissions and Connector pairings.
The cluster-side Secret alone cannot restore a pairing. Use a separate release for demos.
Changing storage settings does not migrate data. Review [metadata and upgrades](#metadata-and-upgrades) first.

Agent workspaces are configured separately on Definitions and Instances.
Neither the Operator nor Connector needs its own PVC.

### Expose the console

On OpenShift/OKD, set `backend.podSecurityContext.runAsUser` and
`backend.podSecurityContext.fsGroup` to `null` in your private values so SCC can
assign UID/fsGroup. Enable `ui.web.route.enabled` and set `ui.web.hostname` to
expose the console using an edge-TLS Route. Configure `backend.web` separately
if you also want a public API Route. Use your hostname and set `backend.auth.apiPublicURL`
when accessing Swagger directly through that origin. Vanilla Kubernetes uses
ClusterIP by default; expose the console/API with your own ingress or Gateway API.

## Cluster connections

Add only stable public identities to the platform values:

```yaml
backend:
  clusters:
    - id: east
      name: East production
    - id: west
      name: West production
```

Expose the **backend** `/internal/connectors/...` endpoint to the managed
cluster over HTTPS. An OpenShift Route or Gateway HTTPRoute configured under
`backend.web` is suitable; the UI proxy does not forward `/internal`. Use a
hostname and certificate the Operator trusts. The endpoint must be reachable
from the elected Connector Pod. Do not expose it over plain public HTTP.

For an enrollment-capable Operator, open the cluster's **Connector credentials → Enroll Connector** panel as a platform administrator.
Save the single-use invitation in a private file and follow the generated Helm command in the target kube context.
Set `backend.connectorOperatorChartVersion` to a tested enrollment-capable chart to pin the generated command.
If unset, the command requires `OPERATOR_VERSION` rather than guessing a released version.
Set `ENROLLMENT_FILE` to the private invitation file path.
Use `OPERATOR_RELEASE` and `OPERATOR_NAMESPACE` for nondefault installations.
The command uses the configured cluster ID and `backend.auth.apiPublicURL`; if there is no HTTPS API origin, set `CONNECTOR_ENDPOINT` to the trusted, externally reachable backend URL.

The invitation expires after 15 minutes. It cannot submit responses or retrieve management requests.
The elected Connector exchanges it once for a cluster-bound runtime token and stores it in a named Secret.
The backend stores only credential hashes. A registration is not proof of connectivity: wait for **Online**.
Generating another invitation invalidates the previous unused one. Pending invitations are not exported in platform backups.
An active runtime credential blocks a replacement enrollment until explicitly revoked.
If the first response is lost, revoke the issued credential and generate a fresh invitation. The backend never replays its plaintext.
Revocation disconnects remote management. Local workloads keep running.
To pair the same installation again, stop the Connector, clear the revoked token from its named runtime Secret and provide a new invitation before starting it.
A failed authentication never triggers automatic enrollment.

For GitOps, prefer `connector.enrollmentSecret` (existing Secret containing `token`) instead of `--set-file connector.enrollmentToken`.
The latter retains the invitation in Helm history.
For a private CA, mount `ca.crt` via the enrollment Secret and set `connector.caFile=/var/run/agentrally-enrollment/ca.crt`.
After enrollment, remove only the `token` key so that the CA remains available at restart.

With a pause-capable Operator chart, change only `connector.enabled` to pause or resume management.
Keep the original ID, endpoint and enrollment Secret name on both upgrades.
Removing the pairing configuration can delete the runtime Secret. Revoke the credential before permanently disconnecting.

Pairing authenticates the installation. It does not delegate access by Group.
The Connector ClusterRole still permits cluster-wide get, list, create and delete on Secrets and ConfigMaps.

**Older Operators / manual rotation:** the existing administrator `POST /v1/clusters/{clusterId}/connector-tokens` endpoint still issues a runtime token directly.
Copy it once into the Operator release namespace. For example:

```sh
kubectl --context MANAGED_CLUSTER -n OPERATOR_NAMESPACE create secret generic agentrally-connector-credentials \
  --from-file=token=/private/path/runtime-token
```

For a private backend CA, add `ca.crt` to the same Secret and set
`connector.caFile: /var/run/agentrally-connector/ca.crt`. Enable the Operator
Connector with the same cluster ID:

```yaml
connector:
  enabled: true
  endpoint: https://api.example.com/
  id: east
  credentialsSecret: agentrally-connector-credentials
```

Apply these values in the Operator's own Helm release. The Operator chart owns
its Connector RBAC and does not install resources in the management cluster.
The connection becomes **Online** when its elected replica polls successfully.
For manual rotation, issue a new runtime token, replace the runtime Secret's token, confirm
connectivity, then revoke the old token in the console. Keep only one active
Connector worker per cluster ID.
The chart requires one backend replica for both SQLite and PostgreSQL because polling sessions and pending work live in memory.
Use YAML booleans or `--set` for switches. Quoted strings such as `"false"` fail validation.

| Symptom | Action |
| --- | --- |
| Pairing failed but the console shows an active credential | Revoke it, then issue a new invitation. A consumed invitation cannot recover a lost token. |
| Poll returns HTTP 401 | Check the cluster ID and runtime Secret against the active credential. A revoked token requires explicit rotation or pairing. |
| Poll returns HTTP 503 | Check backend `/healthz` and database connectivity first. Keep the existing runtime Secret during recovery. |
| A management write timed out after delivery | Read the resource and check its UID, resourceVersion and status before retrying. |

## Accounts and access

Set `backend.auth.publicURL` to the console origin and optionally `backend.auth.apiPublicURL` to the backend API origin.
Keep secure cookies enabled for HTTPS.
Helm generates bootstrap administrator credentials unless you provide `backend.auth.bootstrapAdminSecret`.
Change the initial password on first login.

Local account self-registration is disabled by default.
Administrators can still create accounts and issue Connector invitations.
To allow public signup, set `backend.auth.registrationEnabled=true` or `AGENTRALLY_AUTH_REGISTRATION_ENABLED=true` for a standalone backend.
On upgrade, review any explicit `true` from an older values file. Disabling signup preserves existing accounts.

The platform chart installs the UI by default and computes its backend Service
origin automatically. Set `ui.orchestrator.url` only to override that origin.
Use `--set ui.enabled=false` to install only the backend API. A successful
backend `/healthz` checks SQL, not every managed cluster; `/v1/clusters` reports
connection availability separately.

## Local Connector verification

Run the targeted enrollment test from the platform checkout with a local Operator checkout and the agent-sandbox v1.0.11 CRDs.
It uses the real console and backend, a disposable Kind cluster and a temporary PostgreSQL database.
It exercises the existing Helm release, Connector and backend restarts, upgrade, pause and resume, database disconnect and recovery, Group management, revocation and replay rejection.
It does not launch sandbox workloads.

```sh
export AGENTRALLY_OPERATOR_DIR=/path/to/agentrally-operator
export AGENTRALLY_SANDBOX_CRD_DIR=/path/to/agent-sandbox/helm/crds
export KIND=/path/to/kind
make check-operator-contract
bash scripts/test-native-kind.sh --enrollment-only
```

Use `AGENTRALLY_OPERATOR_CHART` to select a local chart archive.
Set `AGENTRALLY_OPERATOR_IMAGE` and `AGENTRALLY_CONNECTOR_IMAGE` to tagged local images to skip builds.
The browser uses Playwright's Chromium by default. Set `CHROMIUM` to an installed browser if necessary.

To include discovery, set `AGENTRALLY_E2E_KUBECAN_CHART` to the kubecan v0.0.1 chart directory and `AGENTRALLY_E2E_KUBECAN_IMAGE` to the corresponding local image.
The test reads the Kind StorageClass through the Connector and checks the console.
Without kubecan, it checks that the Connector stays online with an empty inventory.
Run `make e2e-kind` for the separate workload lifecycle suite.

For a local workload run, set `AGENTRALLY_SANDBOX_CHART` to the matching agent-sandbox Helm directory and `AGENTRALLY_SANDBOX_IMAGE` to its tagged local controller image.
Set `AGENTRALLY_E2E_RUNTIME_IMAGE` to the local runtime image.
The default CNI is Cilium. `AGENTRALLY_CILIUM_CHART` accepts a local chart archive.
Use `AGENTRALLY_E2E_CNI=kindnet` for a lifecycle run without Cilium. This mode does not verify NetworkPolicy enforcement.

## Local release checks

Use a clean checkout with the matching Operator source and local image tags.
Run `make check`, `make check-operator-contract`, `make auth-test`, `make test-api`, `make test-ui` and `make tool-gateway-test`.
Use the separate Kind runs above for workload and PostgreSQL recovery coverage.

Run `make security` with govulncheck and gitleaks.
Run `make images` for local builds and `make release-artifacts` with Helm, go-licenses, jq and govulncheck installed.
Use a disposable copy with matching candidate `version` and `appVersion` in `Chart.yaml` to avoid overwriting an earlier build.
From `dist/agentrally/<appVersion>`, run `sha256sum -c SHA256SUMS`.
Verify the packaged chart with the same local images in Kind before publishing.

## Local development

Create a private connection file (do not commit it):

```json
[
  {"id":"east","name":"East"},
  {"id":"west","name":"West"}
]
```

```sh
AGENTRALLY_CLUSTERS_FILE=/private/connections.json \
AGENTRALLY_SQLITE_PATH=/absolute/private/agentrally.db \
AGENTRALLY_AUTH_PUBLIC_URL=http://127.0.0.1:8090 \
AGENTRALLY_AUTH_COOKIE_SECURE=false go run ./orchestrator/cmd/orchestrator
```

Use `AGENTRALLY_BOOTSTRAP_ADMIN_USERNAME`/`AGENTRALLY_BOOTSTRAP_ADMIN_PASSWORD` to initialize a
new local administrator, or use the existing recovery CLI with the password on
stdin. Empty cluster configuration is valid for account/API-document development.
The Operator must reach this local backend using a trusted HTTPS endpoint before
the cluster comes Online. Start the console separately:

```sh
AGENTRALLY_UI_ADDR=127.0.0.1:8090 \
AGENTRALLY_ORCHESTRATOR_URL=http://127.0.0.1:8080 go run ./ui/cmd/ui
```

The UI serves static modules and proxies `/v1` to the Orchestrator. It needs no
Kubernetes credentials. `/internal` is never proxied.

Cluster identity file changes require a backend rollout. Helm cluster metadata
changes trigger one through the pod checksum. Token issue and revocation do not
require a backend rollout. Keep cluster IDs stable while rotating credentials.

## OAuth2 login through OpenID Connect

Standard OIDC login is optional and configured at installation. Local accounts
and the bootstrap administrator remain available. Configure a confidential OIDC
client with authorization-code flow, S256 PKCE and the exact redirect URI:
`https://YOUR_CONSOLE_HOST/v1/auth/oidc/callback`. Set `backend.auth.publicURL`
to that HTTPS console origin (or the API origin for a standalone backend).
For a backend without the console, initiate `/v1/auth/oidc/login?next=/docs/`
to land in Swagger after authentication. Signing out revokes the AgentRally session;
it does not terminate the issuer session.

Create the client-secret Secret in the backend namespace from a protected file:

```sh
kubectl --context YOUR_CONTEXT -n YOUR_NAMESPACE create secret generic agentrally-oidc \
  --from-file=client-secret=/secure/path/client-secret
helm upgrade --install agentrally charts/agentrally --kube-context YOUR_CONTEXT -n YOUR_NAMESPACE \
  -f YOUR_PLATFORM_VALUES \
  --set backend.auth.oidc.enabled=true \
  --set backend.auth.oidc.existingSecret=agentrally-oidc \
  --set backend.auth.oidc.issuerURL=https://identity.example/realms/example \
  --set backend.auth.oidc.clientID=agentrally \
  --set backend.auth.publicURL=https://agentrally.example.com
```

The [chart values](../charts/agentrally/values.yaml) define the full `backend.auth.oidc` parameter set.
`existingSecret`/`clientSecretKey` reference the client credential; it is never
returned in `/v1/auth/config` or sent to the UI. `displayName` controls the login
button. `scopes` defaults to `openid profile email`; `openid` is always included.
For a private issuer CA, set `caSecret` and `caKey`; TLS certificate verification
remains enabled. Issuer discovery and all discovered endpoints must use HTTPS.
Rotate referenced secrets by updating them and rolling the backend.

On first login, exact issuer/subject identity creates an ordinary platform
account; the display name comes from verified claims. Email or username matches
never merge an external identity with an existing local account, and external
claims never grant administrator or AgentGroup permissions. Administrators must
assign Group membership normally. External passwords are managed at the issuer;
local password changes/resets cannot enable password login for an OIDC account.

OIDC uses short-lived browser-bound, single-use state in shared SQL, S256 PKCE,
nonce and verified ID Tokens, then issues the same durable revocable platform
session used by password login. The callback uses a Lax state cookie for the
cross-site redirect; normal cookie writes still require CSRF and trusted Origin.
Provider tokens are not retained or passed in the browser redirect.

Metadata export now writes format 5 and imports formats 2 through 5. It preserves
identity bindings but excludes in-flight login attempts. Disabling OIDC prevents
new OIDC logins; existing platform sessions follow normal expiry/revocation.
Without a configured issuer/client Secret the feature stays disabled and the
SSO button is absent. Provider-specific live acceptance requires actual issuer
configuration; the local acceptance suite uses a TLS provider with real signed
ID Tokens and enforces S256.

## E2B execution availability

This release has no cluster execution transport, so E2B sandbox admission,
commands and file access are unavailable.
The chart omits E2B from its values and rejects legacy overrides that enable it.
Manual `AGENTRALLY_E2B_ENABLED=true` configuration also fails startup.

## Optional MCP tool gateway

This is the agentgateway data plane for remote MCP tools.
Enable it on the platform release using `toolGateway.enabled`, an HTTPS
`toolGateway.publicURL`, exact `toolGateway.allowedOrigins` and `toolGateway.web`
Route/Gateway settings. The hostname must match the public URL. An empty origin
allowlist exposes no tool sources. Configure only origins reachable from its Pod.

The chart uses the pinned upstream image and the Orchestrator image for config
sync; it adds one Pod and no database or Kubernetes permissions. Admin/stats ports
remain private. An installation control Secret is generated and retained, or
`toolGateway.existingSecret` supplies a `control-token` of at least 32 characters.
Secrets belong in Kubernetes, never values or Git. Rotate the control credential
by rolling both Orchestrator and gateway. Its private HTTP control channel relies
on trusted cluster networking; use a TLS mesh if in-cluster encryption is required.
The gateway uses the backend Pod security context on OKD.

Only an enabled gateway needs a credential encryption key.
Provide `backend.credentialKeySecret` with a `key` entry containing a base64-encoded 32-byte key, or let Helm generate it on first enablement.
Disabling the gateway removes the backend's key reference and retains the generated Secret.
Reuse the same key when re-enabling the gateway or restoring its encrypted credentials.

See [configuration values](../charts/agentrally/values.yaml) and
[tool configuration](usage.md#tools-and-calling-keys).

## Metadata and upgrades

SQLite remains the default (single replica, local/Block PVC; not NFS WAL).
PostgreSQL uses an external DSN Secret. The existing database remains suitable for
platform accounts, but old resources are not automatically mapped or migrated.

```sh
# Password on stdin; revokes that user's sessions and requires a new password.
/path/to/orchestrator admin-reset USERNAME
/path/to/orchestrator metadata-export /private/native-backup.json
/path/to/orchestrator metadata-import /private/native-backup.json
```

Metadata snapshots use formatVersion 6 and contain account hashes, sessions,
exact-UID grants, Connector token hashes, encrypted management credentials and
optional adapter configuration. Import accepts versions 2 through 6, requires an empty database and runs in one
transaction. Protect these backups as secrets. Kubernetes resources and mounted
installation credentials require their own backups; SQL snapshots do not restore
workloads or provision PVCs. Imported Connector tokens are revoked: issue a new
token and update the Operator Secret before reconnecting. Preserve the management
credential encryption key Secret with the snapshot to re-enable tool sources.

Restored tool gateways remain disabled and their calling keys are revoked.
Review the live Group/Namespace/Secret identities, save the gateway configuration,
enable it and issue new calling keys. The existing E2B restore restrictions still
apply. Rotating the tool gateway control Secret requires rolling out both the
backend and gateway deployments.


Before upgrading an existing installation, keep its Helm release, namespace,
cluster IDs, bootstrap/control Secrets and metadata PVC. The chart directory/name
change does not require a new release. Save the previous **effective values** to a
protected file, review them, and use that file for the upgrade. Do not install a
second release against the same metadata database.

Preserve the exact `backend.storage.sqlite.path` and
`backend.storage.sqlite.persistence.existingClaim` settings. The metadata volume
is mounted at the configured database file's parent directory, so an existing
filename remains usable without copying or renaming the database. Changing a path
to a new filename opens a different database. Keep the previous workload selectors
through `backend.workloadSelectorName`, `ui.workloadSelectorName`,
`toolGateway.workloadSelectorName`; Deployment selectors are immutable. Native workload namespaces and PVC references
are read from live status and are never renamed by the platform.

New builds use `agentrally-*` images/binaries and `AGENTRALLY_*` configuration
variables. Existing private Helm values must select images built from this source;
update manually configured environment variables too. The `backend.*` Helm values
remain stable. Coordinate Orchestrator, UI and tool-gateway sync
upgrades because their private configuration changes together. Cookie
names change with the product identity, so browser users must sign in again.

Preserve existing E2B metadata and credentials until their retirement is complete.
Native resource changes require the selected Operator contract; changing the
compatibility pin requires fresh contract and cluster tests.
