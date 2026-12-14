# Security

## Reporting

Do not put credentials, exploit details affecting a live installation or private
cluster data in a public issue. Use the repository host's private vulnerability
reporting feature when it is enabled. If that feature is unavailable, open an
issue containing only a request for a private contact channel; wait for the
maintainer to establish one before sharing details. This project currently has
no dedicated security email address or response-time guarantee.

Only the latest alpha source/release is maintained. Fixes are published in a
new release; production support and backports are not currently promised.

## Trust boundaries

- Administrators configure stable cluster IDs and issue scoped Connector tokens.
  The Operator connects outbound over verified HTTPS. Protect and rotate its
  token Secret; the Orchestrator stores only token hashes. The backend has no
  execution-cluster kubeconfig or Kubernetes RBAC.
- The Operator validates Group and Namespace identity and executes restricted
  native AgentRally CR requests. Authorized Group members can create
  same-namespace Opaque or registry Secrets through a write-only API. Secret
  reads return metadata only; deletion requires the resource identity and
  version created through the Connector. The Orchestrator does not modify Pods,
  Sandboxes or PVCs. Native Operator and Core identities have their own RBAC.
- Platform group membership binds the cluster and actual AgentGroup UID. Same-name
  recreation requires new grants. Group namespace ownership is checked before
  workload/reference access. Kubernetes RBAC/admission still constrains requests.
- The public API lists Secret names and identity metadata only; it strips values,
  keys and annotations. Key names are echoed only after a successful UI creation.
  Native PodTemplate content is visible to group members, so put credentials in
  Secret references rather than literal environment values or annotations.
- The optional tool gateway resolves upstream credentials from a management-side
  encrypted store, bound to the exact Group, origin and authentication type.
  Its separate private control listener sends upstream credentials to
  agentgateway configuration held in an in-memory volume.
  Control endpoints require an installation credential and are restricted by
  NetworkPolicy; only `/mcp` is published. Cluster networking must be trusted for
  the private HTTP channel, or protected by a TLS service mesh. Inbound calling
  keys are distinct from console sessions and upstream credentials. Every new
  request rechecks the account, membership, key and native identities. Running
  calls may complete after revocation. Access logs record principal/tool identity,
  not arguments, results or credential values.
- Application traffic and authentication belong to images/native routing.
  NetworkPolicy depends on an enforcing CNI; capability discovery does not verify
  packet enforcement, execution or isolation.
- Protect bootstrap passwords, platform SQL, session data, native backups,
  Connector tokens, the separate credential encryption key and Kubernetes
  Secret/PVC data. Native metadata snapshots do not contain workload state or
  plaintext Connector tokens; encrypted gateway credentials require the key.

Credential POST bodies have a 16 KiB outer limit and a five-second read deadline;
individual handlers also validate their own smaller inputs. Bodies are read
before acquiring password-computation slots. E2B execution access is unavailable
in this release; the retained experimental streaming handlers are not enabled.

Run `make security` with govulncheck and gitleaks installed. Checks cover the API,
backend and UI modules. The independently released
Operator has its own checks; platform CI tests the exact compatibility pin in
`tests/operator.lock.json` against real CRDs and execution lifecycle.
Static scanner findings are not live exploitation evidence.
