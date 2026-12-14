# AgentRally Helm chart

One release installs the backend and optional UI as separate Deployments and
ClusterIP Services. Install AgentRally Operator and upstream agent-sandbox separately
in each managed cluster. This chart does not install CRDs or grant cluster access.

```sh
helm upgrade --install agentrally ./charts/agentrally -n agentrally-system --create-namespace \
  -f values.local.yaml
```

Keep only your overrides in `values.local.yaml`. Set
`backend.auth.publicURL` to the exact browser origin. Cluster entries contain
public IDs and names only; the Operator connects to the backend using a token
issued in the administrator console.

SQLite defaults to a retained 1 GiB PVC.
For a disposable demo use [ephemeral.yaml](../../examples/values/ephemeral.yaml).
Replacing the backend Pod discards accounts, permissions and cluster pairings in that mode.
For an external database use [postgresql.yaml](../../examples/values/postgresql.yaml) and an existing DSN Secret.
Include the same overrides on every upgrade. Changing storage settings does not migrate data.

Run one backend replica with either database. Each active Connector poll and its pending requests belong to one backend process.
Pass boolean switches as YAML booleans or with `--set`. Helm rejects strings such as `--set-string ui.enabled=false`.

| Value | Purpose |
| --- | --- |
| `backend.image`, `ui.image` | Separate image repositories; empty tags use chart appVersion |
| `backend.clusters` | Public cluster IDs and display names |
| `backend.connectorOperatorChartVersion` | Optional Operator version for the enrollment command. Leave empty until a compatible chart is available. |
| `backend.credentialKeySecret` | Existing encryption key Secret for Tool Gateway. By default Helm generates and retains it when the gateway is first enabled. |
| `backend.auth` | Bootstrap account, trusted origins and secure-cookie settings |
| `backend.auth.registrationEnabled` | Local account self-registration, off by default. Independent of Connector enrollment. |
| `backend.auth.oidc` | Optional standard OIDC login: issuer, client ID, Secret reference, scopes, display name and private CA |
| `backend.storage` | SQLite persistence or PostgreSQL DSN Secret |
| `ui.enabled` | Defaults to true; false deploys only the backend |
| `ui.orchestrator.url` | Optional override; defaults to this release's backend Service and port |
| `backend.web`, `ui.web` | Optional Gateway HTTPRoute or OpenShift Route |

For OpenShift/OKD, set `backend.podSecurityContext.runAsUser` and
`backend.podSecurityContext.fsGroup` to `null` so SCC can assign them.
For API-only installation, set `ui.enabled=false` and configure
`backend.auth.publicURL`/`apiPublicURL` for the API origin.
The backend Service is named `<release>-backend`; the console is `<release>-ui`.
Long release names receive a stable hash before component suffixes.

Public exposure is disabled by default. Route/HTTPRoute values do not create a
Gateway, provision certificates or install an ingress controller. Externally
managed Secret/PVC references are retained. The generated bootstrap Secret and default SQLite PVC remain after uninstall.
If Tool Gateway was enabled, preserve its generated control and encryption key Secrets too.

[Installation and upgrades](../../docs/installation.md) · [Values](values.yaml)
