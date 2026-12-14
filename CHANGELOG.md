# Changelog

## Unreleased

- Pair a Connector with a single-use, cluster-bound invitation. Retain manual
  rotation and require administrator action after revocation or a lost exchange.
  PostgreSQL handles simultaneous exchanges without issuing a second credential.
- Restrict the backend to one replica for both databases. Reject string-valued
  Helm switches and provision the credential encryption key only for Tool Gateway.
  Existing generated keys are retained. Local account signup is opt-in.
- Distinguish a storage outage from a rejected Connector credential.
  Check backend restart, PostgreSQL recovery and snapshot import during local validation.
- Update the Go toolchain to 1.26.12, x/net to v0.64.0 and go-jose to v4.1.6.

- Remove the standalone execution-access component, its image/chart, mTLS
  connection configuration and deployed SDK acceptance suites. Keep native Kind
  lifecycle/PVC coverage independent. Retain E2B metadata and local protocol tests,
  while rejecting unsupported SDK enablement, admission, activation and key issuance.

- Consolidate installation, architecture and usage documentation; remove standalone
  feature specifications, rollout/validation records and duplicate component guides.
- Unify independently installed platform and execution charts under `charts/`.
- Use `agentrally` modules, images, binaries and `AGENTRALLY_*` configuration;
  preserve the native API group and pinned Operator compatibility contract.
  Existing releases must retain selectors, PVCs and metadata paths during upgrades.

- Remove bundled Agent examples, sample deployment values and their build jobs.
  Keep managed-cluster installation RBAC under `deploy/rbac` and generate native
  test requests within the lifecycle suite. Redact private deployment addresses
  from public validation records and remove private registry defaults from tests.

## 0.3.28

- Clarify persistent storage in the console with dedicated mount/PVC summaries,
  live form previews, capacity and access details, and explicit suspend, restart
  and deletion behavior for private versus externally managed PVCs. Keep stale
  template revisions and unavailable PVC observations explicit.

## 0.3.27

- Reorganize console navigation around work, integrations and platform management;
  add scoped Agent/template inventories, explicit OIDC/installation status, a tool
  gateway directory and structured E2B binding/key management. Correct the template
  inventory API path and keep one-time credentials out of navigation/storage.
- Move backend source and the Go module to `orchestrator` / `agentrally/orchestrator`;
  update build, CI, documentation and acceptance scripts for the new layout.

## 0.3.26

- Add an optional agentgateway integration for remote HTTP MCP sources: exact-UID
  AgentGroup isolation, tool allowlists, service Secret references, revocable
  principal-bound calling keys, structured console configuration, connection
  discovery and current group metrics. Native installations keep it disabled.
  Portable metadata snapshots advance to format 5; restored gateway keys remain
  revoked. Add real agentgateway/process/browser end-to-end CI coverage.
- Disable Kubernetes Service environment injection for the backend and tool
  gateway to avoid collisions with application configuration.

- Use AgentRally as the product name and retain `agentrally` as the engineering codename.
- Bound credential request bodies to 16 KiB and five seconds before password
  computation admission. Incomplete anonymous requests no longer block valid
  logins; the console proxy forwards early timeout responses.
- Update platform and example Go baselines to 1.26.10 and affected `x/net`
  dependencies to 0.60.0. Rebuild images to pick up these security fixes.
- Pin the Operator compatibility baseline to the exact revision in
  [tests/operator.lock.json](tests/operator.lock.json), synchronize native schemas,
  and run contract/kind checks automatically for PRs, main pushes and scheduled
  runs. Release artifact preparation requires both checks to succeed.
- Include independent Agent examples in formatting, tests, vet, vulnerability
  scans and license collection. Example images now use the repository root as
  their build context and include project, Go and dependency license material.

## 0.3.25

- Consolidate backend and optional console into one platform chart and release.
- Add installation-configured OIDC and structured Workspace forms.
- Adapt the native API and console to AgentDefinition/AgentInstance. This is a
  breaking change from AgentClaim; see the
  [architecture and ownership](docs/architecture.md).
- Add native and SDK lifecycle coverage against real isolated Operator/Core
  infrastructure, including private/retained PVCs and tenant isolation.
