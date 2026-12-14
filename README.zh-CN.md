# AgentRally

[English](README.md) · [安装文档](docs/installation.md) · [API](api/README.md)

通过统一的 Web 控制台和 API，管理多个 Kubernetes 集群中的 Agent。

AgentRally 连接你的集群，按组组织 Agent，提供可复用配置、生命周期操作和访问管理。
AgentRally Operator 与 [agent-sandbox](https://github.com/kubernetes-sigs/agent-sandbox)
负责集群内的执行分配、运行和存储。

## 功能

- **多集群管理**：集中查看 Kubernetes、OpenShift/OKD 集群中的 Agent、定义、能力和状态条件。
- **可复用的 Agent 定义**：通过表单或 API 配置镜像、资源、环境变量、Secret 引用与工作区默认值，
  从已发布的配置版本创建独立实例。
- **生命周期操作**：支持创建后暂不启动，以及启动、暂停、恢复和重启；查看已接受配置与实际执行状态。
- **持久化工作区**：使用执行私有存储或挂载已有 PVC，明确挂载路径、访问模式和数据保留行为。
- **身份与权限**：支持本地账号、可选 OIDC 登录，以及 AgentGroup 成员授权。
- **MCP 工具接入**：可选集成 [agentgateway](https://github.com/agentgateway/agentgateway)，
  配置受允许的工具来源、工具白名单、Secret 引用和调用密钥。

## 开始使用

先在每个托管集群安装 AgentRally Operator 和 agent-sandbox。
[安装指南](docs/installation.md) 包含兼容的 Operator 版本、集群权限、连接、存储和外部访问配置。

为自己的镜像仓库构建镜像。

```sh
AGENTRALLY_IMAGE_PREFIX=YOUR_REGISTRY/YOUR_NAMESPACE make images push-images
```

参照[最小配置示例](docs/installation.md#build-and-deploy)在 `values.local.yaml` 中填写镜像仓库和控制台地址。
`backend.clusters` 只填写集群 ID 和名称。

```sh
helm upgrade --install agentrally ./charts/agentrally \
  --kube-context YOUR_MANAGEMENT_CONTEXT \
  --namespace agentrally-system --create-namespace \
  --values values.local.yaml
```

默认安装控制台，并为 SQLite 创建 1 GiB 的 PVC。卸载时保留该卷。
临时体验和外部 PostgreSQL 可选用[其他存储配置](docs/installation.md#backend-metadata-storage)。
无论使用哪种数据库，后端都只支持单副本。
用户自主注册默认关闭。

用初始管理员账号登录控制台，[配对 Connector](docs/installation.md#cluster-connections)。
集群上线后即可创建 AgentGroup、AgentDefinition 和 AgentInstance。
环境变量、Secret、工作区存储和生命周期操作见[使用指南](docs/usage.md)。

控制台可选，设置 `ui.enabled=false` 即可只安装管理 API。
OIDC 和 MCP 工具在安装时分别配置。
已有安装请遵循[升级步骤](docs/installation.md#metadata-and-upgrades)。

## 工作方式

原生生命周期沿用 Kubernetes 资源模型：

```mermaid
flowchart LR
    Client[控制台 / API 客户端] --> Orchestrator
    Connector[Operator Connector] -->|主动发起 HTTPS 轮询和回传| Orchestrator
    Connector --> Kubernetes[Kubernetes API]
    Kubernetes --> Operator[AgentRally Operator]
    Operator --> Sandbox[agent-sandbox]
```

Orchestrator 负责连接、协议转换和访问授权。Operator 收敛 Agent 配置与生命周期，
agent-sandbox 管理执行 Pod 和卷。控制台或 Orchestrator 离线后，已接受的资源仍由控制器继续处理。

组件职责、资源流与可选的执行和工具访问链路见[架构文档](docs/architecture.md)。

## 文档

| 指南 | 内容 |
| --- | --- |
| [安装](docs/installation.md) | Kubernetes/OKD 安装、连接、OIDC、网关、备份与升级 |
| [使用](docs/usage.md) | 定义、实例、工作区、权限、MCP 工具与 E2B 接入 |
| [架构](docs/architecture.md) | 组件、资源流和职责边界 |
| [API](api/README.md) | HTTP 契约和交互式 API 文档 |

AgentRally 当前为 Alpha，暂不提供 E2B 执行访问。另见[支持范围](SUPPORT.md)、[版本变更](CHANGELOG.md)和[安全问题报告](SECURITY.md)。

## 许可证

[Apache-2.0](LICENSE)。第三方声明见 [THIRD_PARTY.md](THIRD_PARTY.md)。
