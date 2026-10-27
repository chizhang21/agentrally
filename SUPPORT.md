# Support and release scope

AgentRally is alpha software. APIs and CR schemas may change before a stable release.
The current backend requires one Orchestrator replica for metadata writes,
including when using PostgreSQL. UI deployment is independent. Operator
availability and lifecycle behavior follow its own chart and upstream Core.
E2B execution access is unavailable in this release; retained protocol tests do
not establish a deployable SDK service.

Source checks, local process tests and disposable-cluster execution cover
different [architecture boundaries](docs/architecture.md). They do not cover every
Kubernetes release, RuntimeClass, CSI driver or CNI. Discovery observes configuration; execution,
network enforcement and storage durability need separate validation.

Images and charts can be built from source. Configure your own registry and
cluster connections using [installation](docs/installation.md).

Report reproducible bugs through issues with versions, installation method,
redacted errors and minimal steps. Do not attach credentials or metadata backups.
Use [SECURITY.md](SECURITY.md) for private vulnerability reporting.
