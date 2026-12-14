# AgentRally

[简体中文](README.zh-CN.md) · [Documentation](docs/installation.md) · [API](api/README.md)

Manage agents across Kubernetes clusters from one web console and API.

AgentRally connects your clusters, organizes agents into groups, and provides
reusable configurations, lifecycle controls and access management. AgentRally
Operator and [agent-sandbox](https://github.com/kubernetes-sigs/agent-sandbox)
handle allocation, execution and storage inside each cluster.

## Features

- **Multi-cluster management.** Browse agents, definitions, capabilities and
  conditions across configured Kubernetes and OpenShift/OKD clusters.
- **Reusable agent definitions.** Configure container images, resources,
  environment variables, Secret references and workspace defaults through
  structured forms or the API. Create independent instances from published revisions.
- **Lifecycle controls.** Create without starting, start, suspend, resume or
  restart an agent. Inspect accepted configuration and observed execution state.
- **Persistent workspaces.** Use execution-private storage or mount an existing
  PVC, with explicit mount paths, access modes and retention behavior.
- **Identity and permissions.** Local accounts, optional OIDC login and
  AgentGroup membership control access to resources.
- **MCP tools.** Optionally integrate [agentgateway](https://github.com/agentgateway/agentgateway)
  with approved tool sources, tool allowlists, Secret references and calling keys.

## Getting started

Install AgentRally Operator and agent-sandbox in each managed cluster first.
The [installation guide](docs/installation.md) covers the supported Operator
revision, cluster permissions, connections, storage and external access.

Build the images for your registry.

```sh
AGENTRALLY_IMAGE_PREFIX=YOUR_REGISTRY/YOUR_NAMESPACE make images push-images
```

Use the [minimal values example](docs/installation.md#build-and-deploy) for your image repositories and console origin.
Add only public cluster IDs and names to `backend.clusters`.

```sh
helm upgrade --install agentrally ./charts/agentrally \
  --kube-context YOUR_MANAGEMENT_CONTEXT \
  --namespace agentrally-system --create-namespace \
  --values values.local.yaml
```

The default installation includes the console and a retained 1 GiB SQLite PVC.
See [storage options](docs/installation.md#backend-metadata-storage) for disposable demos and external PostgreSQL.
The backend runs as one replica with either database.
Local self-registration is off by default.

Sign in as the bootstrap administrator and [pair a Connector](docs/installation.md#cluster-connections).
Once the cluster is online, create an AgentGroup, an AgentDefinition and an AgentInstance.
See the [usage guide](docs/usage.md) for environment variables, Secrets,
workspace storage and lifecycle operations.

The console is optional: `ui.enabled=false` installs the management API alone.
OIDC and MCP tools are configured separately during installation.
For an existing installation, follow the [upgrade procedure](docs/installation.md#metadata-and-upgrades).

## How it works

The native lifecycle follows the Kubernetes resource model:

```mermaid
flowchart LR
    Client[Console / API clients] --> Orchestrator
    Connector[Operator Connector] -->|Outbound HTTPS poll and response| Orchestrator
    Connector --> Kubernetes[Kubernetes API]
    Kubernetes --> Operator[AgentRally Operator]
    Operator --> Sandbox[agent-sandbox]
```

The Orchestrator handles connections, protocol translation and authorization.
The Operator reconciles agent configuration and lifecycle; agent-sandbox manages
execution Pods and volumes. Accepted resources continue reconciling when the
console or Orchestrator is offline.

See [architecture](docs/architecture.md) for ownership boundaries and optional
execution/tool access paths.

## Documentation

| Guide | Contents |
| --- | --- |
| [Installation](docs/installation.md) | Kubernetes/OKD setup, connections, OIDC, gateways, backups and upgrades |
| [Usage](docs/usage.md) | Definitions, instances, workspaces, permissions, MCP tools and E2B access |
| [Architecture](docs/architecture.md) | Components, resource flow and ownership |
| [API](api/README.md) | HTTP contract and interactive API documentation |

AgentRally is alpha software. E2B execution access is currently unavailable. See [support scope](SUPPORT.md),
[release notes](CHANGELOG.md) and [security reporting](SECURITY.md).

## License

[Apache-2.0](LICENSE). Third-party notices are listed in [THIRD_PARTY.md](THIRD_PARTY.md).
