# AgentRally Orchestrator Backlog

本轮目标是让 AgentRally 的后端与 Gateway 通过 Operator Connector 完成 AgentInstance 的资源管理、任务调用与生命周期决策：连接隔离集群，根据 `/ping` 和调用记录发出启停意图，并在保留期内按原 AgentInstance ID 恢复数据。Orchestrator 不直接访问 Kubernetes API、Agent Service 或 Pod。

版本：2026-10-29。本文将后端和 Gateway 统称 Orchestrator。`ORCH-*` 为本组件任务，`OP-*` 指配套的 [Operator backlogs](https://chatgpt.com/space/page_8fd53e709eec8191bb510eeb98461f85)。所有 Orchestrator 开发条目均待实施；本文完成范围、优先级与验收规划，不表示实现已经完成。P0 覆盖 M0～M2 的完整 AgentInstance 闭环，P1 为后续运行完善，P2 为治理增强。编号保持稳定，不代表实现顺序或工期；A/B 表示原条目的分期范围，不增加领域对象。

当前没有生产工作负载。CRUD、CRD、协议、配置、命名和持久化 schema 的变更直接采用选定的新契约，两仓库同步调整。首版不承担旧版本迁移：不实现历史数据转换、旧命名映射、旧接口别名、兼容 adapter、双读双写、协议降级或升级过渡流程；开发与测试按新契约初始化。协议中的版本字段用于识别当前支持的契约，不代表需要保留历史版本实现。

同一版本运行期间的授权、UID/resourceVersion 校验、幂等、断连恢复、版本绑定及数据保留仍是交付要求。删除后恢复 AgentInstance 是产品能力，不属于旧版本数据迁移。尚未实现的 Operator 能力继续作为发布前置，不能用兼容回退代替。

Operator 已提供 scoped management v2、实例执行观测和默认关闭的 JSON/SSE invocation preview，Orchestrator 尚未实现对应服务端。[R3][R6] 当前缺口包括 scoped namespaced POST、Secret/PVC 操作、AgentWorkspace 查询、基于观察的 operatingMode 更新，以及保留数据的恢复/GC/purge。先完成新契约对齐和执行身份，再交付管理、调用、自动启停、数据恢复四个可独立验收的阶段；preview 不等于生产调用能力。实例身份、最小 Run 崩溃处理和基础 UI/诊断前移到首次调用之前或随调用交付；完整 outbox、异步任务、事件回放和多副本留在 P1。

## 当前系统距离目标有多远

当前仓库已有账户/OIDC、精确 Group UID 绑定的成员权限、原生 CR CRUD、schema 同步，以及可选 MCP tool gateway。主要缺口是 Connector 服务端、经 Connector 的 Agent HTTP/SSE 调用、调用记录、启停决策和 AgentInstance 数据恢复；现有 kubeconfig 直连代码由 Connector 调用直接替换。[R1]

| 能力 | 当前实现 | 目标差距 |
| - | - | - |
| 集群连接 | kubeconfig 直连 Kubernetes API | 补齐 Operator 出站 Connector 的服务端；目标架构仅通过 Connector 访问集群执行能力 |
| 原生管理 | Definition/Instance CRUD、UID/RV 校验与权限已存在 | 管理请求统一使用 Connector，保留权限和归属校验，补齐受限元数据能力 |
| Agent 调用 | 有端点展示；没有完整通用调用闭环 | 按 AgentInstance 请求 Operator 转发 JSON/SSE，无需 Orchestrator 解析 Service 或 Pod |
| 生命周期 | UI 显式动作；旧架构将 Idle 决策放在 Operator | 改为 Orchestrator 消费经 Connector 返回的 `/ping` 与调用记录，再更新 operatingMode |
| 实例身份与存储 | 有原生 Instance，实验 E2B 有专用绑定元数据 | 补齐 AgentInstance ID、删除后保留与恢复关联 |
| MCP gateway | 已有工具配置、调用密钥、Group 权限等基础 | 在已有能力上扩展实例/执行作用域与模型 Broker |
| E2B | 源码保留 adapter/envd；生产 execution.Transport 缺失并禁止启用 | 可复用设计和测试，不作为现成可部署数据面 |
| 高可用 | metadata 写入要求一个 Orchestrator 副本，包括 PostgreSQL | 先完成单副本闭环，再验证多副本的操作与连接所有权 |

不采用“完成百分比”：仓库没有覆盖全部目标的加权验收集，给出百分比会掩盖控制通路、数据通路和存储一致性三项不同的缺口。[R1][R2]

直连代码还有两个消费者：MCP gateway 当前读取执行集群 Secret 中的上游凭证；实验 E2B 即使禁止执行访问，其元数据核查/恢复路径仍有原生 API 调用。ORCH-03 必须覆盖这些路径。MCP 按 D7 从管理侧重新配置凭证，不导入旧来源与密钥；E2B 仅服务于历史元数据的后台路径可以删除，保留的功能不得继续依赖直连。Connector 的“Secret 元数据读取/只写创建”不会提供上游凭证内容。[R5]

## 优先级依据与范围

决策目标是在单副本下交付可管理、可调用、可自动挂起和可恢复的 AgentInstance。现有输入包括本轮已确定边界、27 个条目、当前代码和配套 Operator backlog；没有用户量、团队容量、交付日期、实测冷启动指标或客户调研，因而不承诺工期或节省比例。

采用 **MoSCoW + ICE + 硬依赖排序**。MoSCoW 决定首版范围，ICE 比较工作包的相对投入价值，技术和安全前置条件决定实际顺序。RICE 缺少 reach/effort 数据，本轮不估造；Kano 缺少客户研究；Weighted Scoring 缺少已约定的多方权重，暂不使用。补齐这些输入后再复评。

ICE 的 I/C/E 均为 1～10 的**规划判断**，分别代表对首版目标的影响、当前实现路径的清晰度和相对容易程度；不是用户研究结论、成功概率或工期测量。以下按 `I × C × E` 排列，逐项写明判断依据。Must 为 M0～M2 必需项，Should 为 P1 后续项，Could 为 P2 候选项。

27 个条目按共同交付目标归为 10 个比较工作包；每个条目的阶段和前置仍在正文单列。跨阶段子项分别验收，包级分数不相加为工期或资源预算，也不替代条目之间的依赖。

| ICE 顺位 | 工作包及条目 | I/C/E | 分数 | MoSCoW / 优先级 | 实际交付与判断依据 |
| - | - | - | - | - | - |
| 1 | 契约与联合基线：ORCH-01、18 | 10/8/7 | 560 | Must / P0 | M0 起；后续全部依赖身份、能力和错误契约，可复用现有 schema/contract 工具 |
| 2 | 基础 UI 与诊断：ORCH-17A | 8/8/7 | 448 | Must / P0 | 随 M1/M2；已有 console 可复用，但必须等对应 API 有真实观测，不能因高分先做假状态 |
| 3 | 实例身份与版本绑定：ORCH-12A、15A | 10/7/6 | 420 | Must / P0 | M1a 起；调用授权与幂等先决条件，现有 Group UID 与元数据模式可参考 |
| 4 | Connector 管理与接入：ORCH-02～04 | 10/7/4 | 280 | Must / P0 | M1a；已有客户端和 Namespace 身份读取，scoped 创建、Secret/PVC 与其他消费者接入仍需跨仓库完成 |
| 5 | 自动启停与排空：ORCH-07～09 | 9/6/4 | 216 | Must / P0 | M1a 交付 08A，M1b 交付人工停止准入/排空，M1c 再接自动策略；依赖调用记录与停止确认 |
| 6 | Definition 预热：ORCH-16 | 6/7/5 | 210 | Should / P1 | M3；改善等待，但不能替代先完成调用与恢复，镜像命中不等于完整预热 |
| 7 | 调用与最小故障处理：ORCH-05、06、10、11、23A | 10/6/3 | 180 | Must / P0 | M1b；Operator 已有 invocation preview，Orchestrator 接入、Run 与联合负载验证仍是产品闭环关键路径 |
| 8 | 保留与原 ID 恢复：ORCH-12B、13～15A | 9/6/3 | 162 | Must / P0 | M2；存储所有权、GC 和重绑定有真实数据风险，不能靠元数据或 PVC 存在推断成功 |
| 9 | 运行增强：ORCH-15B、17B、19、23B～25 | 7/5/2 | 70 | Should / P1 | M3 按需；多副本、持久派发、异步和回放分别验证，不作为首次同步调用前置 |
| 10 | 模型/工具治理：ORCH-20～22、26、27 | 6/4/2 | 48 | Could / P2 | M4；可在现有 MCP 之上扩展，当前没有足够需求证据把完整治理提前 |

框架分歧集中在调用通路、恢复和预热：调用/恢复的 ICE 低于预热，原因是实现难而非可以删除；它们仍是 Must，先于 Should 的预热。基础 UI 分数高，但只随真实能力逐步交付。完整 outbox 与 HA 分数低不影响 P0 的崩溃处理、访问撤销或有界资源使用。

本轮明确不纳入：新的 Session 领域对象、Orchestrator 直连回退、独立 execution gateway/Relay、重新启用生产 E2B，以及工作流引擎、Memory、独立 Browser/Code Interpreter。P1/P2 保留在路线图，不与 P0 捆绑交付。

以下证据会改变排序，当前都不是已发生事实：

- 如果 OP-21 验证表明数据通路比预计更难，调用工作包 C/E 从 6/3 降为 4/1，ICE 从 180 降到 40。它仍是 Must；应先缩小协议验证范围、复评 M1 排期，不能改回直连或隐藏失败。
- 如果实测首调用等待违反已约定目标，预热 I/C 从 6/7 升为 9/8，ICE 从 210 升到 360。可讨论提前最小预热范围；在没有测量和明确目标前维持 P1。
- 如果部署要求改为必须多副本，应把 ORCH-19 从后续增强拆为新的发布前置，并重排 M0/M1；不能用 PostgreSQL 的存在替代该需求和验证。

评分不衡量全部数据损失风险、依赖复杂度或跨仓库排期，因此不得机械按分数分配实现顺序。下一步是完成 M0 的 function spec 和 OP-21 契约验证，再细化工作量。

## 已确定的组件边界

| Orchestrator 负责 | Operator 负责 |
| - | - |
| 用户/Group/AgentInstance 授权、调用准入与 Run 记录 | 对象归属、资源策略与执行分配 |
| 消费 `/ping`、汇总调用记录、决定启停并更新 operatingMode | 执行意图、报告实际执行与就绪信息 |
| Connector 服务端、连接认证、命令交付与结果处理 | 出站 Connector 客户端、受限资源操作与 Agent HTTP/SSE 转发 |
| 按集群与 AgentInstance 发起调用，处理 JSON/SSE 与错误 | 解析 Sandbox 内部 Service、Pod 和端口，校验当前执行身份，封装内部寻址 |
| 停止接单、排空与任务中断记录 | SIGTERM/终止预算、执行清理和旧目标隔离 |
| AgentInstance 业务归属与恢复关联、原 Revision 选择 | PVC 所有权、保留期 GC、独占重绑定和 Revision 引用保护 |
| Definition 预热策略 API/UI 与调用观测 | 镜像预拉取、Sandbox 池容量、分配及 PVC 绑定 |

AgentRally 仅使用 AgentDefinition、AgentInstance 与一次 `/start` 的调用记录：Definition 定义配置和版本，Instance 绑定身份、生命周期与持久化数据。Kubernetes 仍是原生 desired/observed state 的权威；SQL 保存 AgentInstance 的业务归属与恢复关联，以及调用和连接操作记录。Orchestrator 离线时，Operator 继续执行已接受意图及强制截止策略；新的业务唤醒和空闲决策暂停。

普通、已授权的 `/start` 会唤醒人工挂起与自动挂起。撤销访问、AgentInstance 删除处理中、Group 禁止分配等约束仍要校验；这与“人工挂起可唤醒”不是同一个开关。

权限设计必须同时覆盖调用 API 与原生管理入口。当前 Group 成员具备组内资源管理能力；如果引入只可调用自己实例的普通调用者，就必须区分调用权、实例数据访问权和受信管理权，并阻止该调用者通过原生编辑、工作区引用或恢复入口绕过限制。不能仅增加一个 owner 字段便宣称同组用户隔离；具体角色和初始授权规则由 D2 固化。[R5]

## function spec 前置决策

下列事项必须在相应实现切片开始前形成跨仓库一致的 function spec、字段/错误约定和测试输入。本文保留已确定的产品边界，不在 backlog 中补写三个外显状态的轮转。未决事项是明确的工作产物，不是让各个 handler 在编码时自行选择。责任按组件划分，不虚构人员或日期。

| 决策 | 必须产出的内容 | 责任与最迟时点 |
| - | - | - |
| D1 实例稳定身份 | 采用 Operator 返回的 CR name 作为 instanceId，结合 clusterId/Group UID 确定作用域；固定生成/校验、创建幂等及当前 CR UID 关联，SQL 与 Operator 不各自发明一份冲突身份 | ORCH-01、12 / OP-01、08；M1a 身份实现前 |
| D2 授权模型 | 调用者、所有者/共享访问、受信管理者的权限矩阵；Run/结果/恢复/purge 权限、初始授权与撤权；普通调用者不得通过原生管理绕过限制 | ORCH-12、11、03；M1a 授权实现前 |
| D3 外显状态映射 | 仅 `Active`、`Idle`、`Terminated`；定义初始值、轮转、原生映射、异常与陈旧观测处理，区分状态与原因/正在执行的操作 | ORCH-01、17 / OP-01；相关 API/UI 实现前 |
| D4 Connector 数据通路 | 对齐管理路径 internal/v1、scoped 请求 version: v2，以及 internal/v2 下的 invocation.v1；固定能力门控、目标/执行约束、流帧、取消、错误和连接所有权，以及并发、缓冲、首字节/空闲/总时限和撤权传播预算 | ORCH-01、02、05、11 / OP-04、21；M1b 通路实现前 |
| D5 Run 完成与幂等 | 请求摘要的计算范围、同键重复/冲突、并发策略、Run 查询、JSON 完成条件、SSE 终止证据、重复请求返回方式；已发送字节与 Agent 已接受不能等同 | ORCH-01、06、10、23A；M1b 调用实现前 |
| D6 停止与结果未知 | 统一准入规则、执行观察有效期、停止确认、排空期限、未知结果的核查/人工处置与活动占用释放条件；保留未知结果不等于自动重试 | ORCH-07～10 / OP-03、06、07；人工停止与未知结果规则在 M1b 前，自动策略细节在 M1c 前 |
| D7 连接部署和凭证边界 | 固定 Connector 首次配置、凭证签发/轮换/撤销与离线失败行为；清点全部 API/后台消费者，定义 MCP 管理侧凭证来源和 E2B 保留范围；移除 kubeconfig 与 Activity Lease 依赖，维持单副本写入约束，不新增执行集群 Secret 内容读取能力 | ORCH-02～04、08A / OP-03、04；M1a 安装与接入前 |
| D8 存储与版本恢复 | 管理模式、保留起点/默认值/上限、GC 与恢复独占、原 Revision 保护、依赖删除、external PVC 规则及恢复失败处理；Run/元数据保留单独定义 | ORCH-12B～15 / OP-08～11；M2 存储实现前 |

## 目标控制面与数据面

```mermaid
flowchart TD
  U["客户端"] --> G
  subgraph ORCH["Orchestrator"]
    G["Gateway 与 AgentInstance 协调"]
    D["业务记录与恢复关联"]
    C["Connector 服务端"]
    G --> D
    G -->|"资源管理与实例调用"| C
  end
  C -->|"逻辑请求与响应"| X
  subgraph OP["Operator"]
    X["Connector"]
    R["Controller"]
  end
  X -->|"受限资源操作"| K["Kubernetes API"]
  K -->|"观察变化"| R
  R -->|"协调执行"| A["Agent Pod"]
  X -->|"内部解析后的 HTTP 与 SSE"| A
```

图中表示逻辑调用关系；连接由 Operator Connector 主动出站建立。内部可复用 Sandbox 的 Headless Service 发现 Agent Pod，Service 与地址不成为 Orchestrator 的寻址契约。Controller 负责资源协调，Connector 负责转发。MCP tool gateway 继续处理 Agent 发起的工具访问，其授权方向与客户端调用 Agent 的入口分别定义。

## 两个 Agent HTTP 契约

以下为 AgentRally v1 的建议落地契约，由 ORCH-01 固化 OpenAPI、SDK 示例和一致性测试。借鉴 AgentCore `/invocations` 的 JSON 输入、JSON/SSE 输出；路径使用 `/start`。业务 JSON 由 Agent 自己定义，不能把 AWS 文档中的 `prompt` 示例误当成所有 Agent 的固定 schema。[A1]

| 项目 | v1 约定 |
| - | - |
| `POST /start` | 向 AgentInstance 提交一次任务/消息；调用前由 Orchestrator 请求必要的唤醒并等待 Operator 报告当前执行就绪，它不是 Pod 启动 API |
| 请求 | `Content-Type: application/json`；通过 Definition/adapter 声明业务 schema，首期使用普通 JSON 或 SSE 响应 |
| JSON 响应 | `application/json`；按已约定的 HTTP/adapter 完成条件记录结果；业务内容不由平台猜测，后台工作须由 `/ping` 继续报告 Busy |
| SSE 响应 | `text/event-stream`；经 Connector 逐块转发、及时 flush、有界缓冲与背压；完成/失败证据由 D5 固定，只有 EOF 或连接关闭不能证明任务成功 |
| `GET /ping` | 健康时返回 200 与 Healthy 或 HealthyBusy；失败/超时归 Unknown/Unhealthy，不自动视为空闲 |
| 时间戳 | 可选 `time_of_last_update` 只在状态变化时更新；用 Orchestrator 观测时间判断新鲜度，不因每次 ping 重置业务空闲时钟 |
| 请求上下文 | 传递可信 AgentInstance ID、Run ID、执行标识、Revision 与 trace context；具体字段与注入位置由 ORCH-01 固定，拒绝用户覆盖内部身份 |
| 幂等 | 同一 AgentInstance 内以请求幂等键与请求摘要关联 Run；同键同内容返回同一 Run，同键异内容冲突；定义摘要规范和授权范围，不承诺下游副作用 exactly once |
| Run 查询与重复调用 | P0 提供经授权的状态查询和机器可读原因；重复调用不重派发、不默认附着旧 SSE，也不承诺返回未保存的响应正文；精确 HTTP 返回契约由 D5 固定 |
| 调用目标 | 集群、Group 与 AgentInstance；不接受用户指定任意 URL，不要求 Orchestrator 提供 Service DNS 或 Pod IP |
| 错误 | 定义机器可读原因与 request/run ID，区分鉴权、生命周期冲突、过载、启动超时、Agent 错误和结果未知 |

默认同步 JSON/SSE 闭环。返回 202 并在后台继续执行的通用异步模式拆为 ORCH-24；在可靠完成协议就绪前不能仅凭一个 202 把任务标为成功，也不能仅凭 HTTP 连接关闭判定 Agent 已空闲。不增加强制 `/stop` 或 `/activate` Agent HTTP endpoint。

Run 的内部 Accepted/Dispatching/Running 和终态、操作进度、健康新鲜度都不扩展 AgentInstance 的三个外显状态。取消客户端连接只表示传输结束；是否停止了 Agent 工作必须有独立证据。恢复连接、查询 Run 和读取后续事件不能隐式重新发送 `/start`。

## AgentInstance 身份与外显状态

| 身份 | 生命周期与用途 |
| - | - |
| AgentInstance ID | 实例稳定业务身份；绑定用户/Group 归属，保留期内恢复原数据时沿用；具体生成与存储方式留到 function spec |
| AgentInstance CR UID | 某次 Kubernetes 对象身份；CR 删除重建后变化，不要求恢复旧 Kubernetes UID |
| 当前执行标识 | Operator 返回并核验，内部关联 Sandbox/Pod UID 或等价代次；用于 Run 关联和旧结果隔离，不用于 Orchestrator 解析网络目标 |
| runId | 一次业务调用；新的任务使用新 Run，重试与未知结果处理遵循调用协议 |
| 存储身份 | Operator 管理的保留记录/PVC 身份；恢复不能仅凭同名 PVC 认领 |
| Definition UID 与 Revision | 固定实例接受的版本，恢复沿用，升级显式选择 |

AgentInstance 的外显状态统一定义为 `Active`、`Idle`、`Terminated`。当前 backlog 只定义状态集合，不规定初始状态、转换路径、进入与退出条件、转换时机或异常分支；状态轮转在 function spec 定义及编码阶段考虑与决定。

API 与 UI 使用同一套 AgentInstance 外显状态定义。`Ready`、`Busy`、`Draining`、`Suspended`、`Waking`、`Restoring` 等底层观察或操作过程不再构成另一套外显状态机。原生 `operatingMode`、Conditions、`/ping`、Run 结果和存储保留信息分别保留；它们与 `Active`、`Idle`、`Terminated` 的映射由后续 function spec 明确。下文自动空闲挂起、唤醒、排空和恢复是能力需求，不代表已经确定三个外显状态的轮转规则。

## P0 协议与 Connector

### ORCH-01 固化 Agent 与 Operator 消费契约

**优先级/阶段：** P0 / M0；后续能力变更持续维护。前置为当前两仓库基线核对；联动 OP-01、02、04、21。

**任务：** 交付 D1～D5 的基础 function spec，后续决策在对应切片前补齐。为 `/ping`、`/start`、Run 查询和 Connector 调用能力固定版本、可信上下文、错误、健康新鲜度、输入/流大小与时限。不同 Agent 的业务 schema 通过声明/adapter 接入，不要求 Operator 理解业务 payload。只固定三个外显状态集合，轮转与底层映射由 D3 定义。采用当前 Operator 的 Container 执行身份，覆盖容器重启，不能单靠 Pod UID 判断仍是同一次执行；`processIdentity=false` 时不承诺能识别存活容器内的进程替换。[R3]

**验收：**

- Given 两端使用同一契约 fixture；When 分别处理 JSON、SSE、HealthyBusy、旧执行和未知能力；Then 身份、错误及能力结果一致，不依赖 Service 名称/DNS/Pod IP。
- Given 客户端重复请求、SSE 缺少约定完成证据或 Agent 返回未协商的异步 202；When 处理结果；Then 按 D5 返回可查询 Run 和明确原因，不误报成功或自动重派发。
- Given function spec 尚未定义某项状态映射或资源阈值；When 检查该切片的实现就绪条件；Then 该项不算就绪，不以 AWS 的 ARM64、签名、配额或示例业务字段填补空白。

### ORCH-02 实现 Connector 管理服务端与能力协商

**优先级/阶段：** P0 / M1a。前置 ORCH-01；联动 OP-04、21。

**任务：** 实现 `GET internal/v1/connectors/{id}/requests` 与 `POST internal/v1/connectors/{id}/responses`，遵循当前 Bearer 认证、200/204 轮询、30 秒响应界限、4 MiB 上限、串行交付与重复响应确认。管理请求使用 scoped v2 及其明确允许的无作用域能力发现；路径中的 v1 是当前传输契约的一部分，不要求实现历史管理模式。[R3] 增加管理员配置的集群凭证签发/轮换/撤销流程和能力协商；凭证绑定 clusterId，不能仅相信客户端自报 ID。限制重复活动连接，区分连接存活与 Kubernetes/Agent 可用。调用流使用 D4 的独立能力，不复用管理响应体承载无限 SSE。

**验收：**

- Given 只有已配置 Connector 能向管理端出站；When 执行协商能力内的管理操作；Then 返回原生操作结果，且传输 ACK 与原生 HTTP code 不混淆。
- Given 未认证、错误 clusterId、已撤销或被替换的连接；When 领取请求；Then 不交付新的操作，凭证不出现在列表、日志或浏览器响应中。
- Given Connector 不支持所需协议或能力；When 请求管理或调用操作；Then 明确返回 Unsupported，不降级协议、不改走直连，UI 显示不可用原因。

### ORCH-03 将集群资源管理统一接入 Connector

**现有基础：** `orchestrator/internal/clusters/clients.go` 和 nativeapp 使用直连客户端。[R1]

**优先级/阶段：** P0 / M1a。前置 ORCH-02、04 与 D2/D7；联动 OP-03、04、15。

**任务：** 原生管理、归属核验、引用元数据和 MCP 配置/鉴权统一使用 Connector 与声明的管理侧能力，删除 kubeconfig 客户端、安装挂载和直连回退。使用 Connector 核验的 Group/Namespace 身份，保留 UID/resourceVersion 前置条件；支持 persistent Group 的 Namespace UID 绑定，不要求其 namespace 具有 Group ownerReference。原生 Secret 管理仅允许元数据读取和只写创建。MCP 上游凭证从管理侧重新配置，不能将执行集群 Secret 内容读取加入 Connector。删除仅为历史 E2B 数据保留的后台路径，保留的协议/运行时功能与测试遵守同一接入边界。连接、授权、来源配置与元数据按新契约初始化，无历史身份连续性要求。

直接删除 Activity Lease 的字段、专用配置和消费逻辑，不提供历史字段转换或启停意图迁移。人工动作使用当前 operatingMode 契约；新的自动空闲策略到 M1c 且所需 Operator 能力可用后才开放。scoped namespaced 创建、Secret/PVC 与 AgentWorkspace 能力尚缺时，对应入口明确不可用，不能把其缺失视为已完成管理闭环。[R3][R6]

**验收：**

- Given 全新安装的 Orchestrator 没有执行集群管理凭证且无法直连 Kubernetes/Service/Pod；When 运行原生管理和 MCP 功能；Then 仅使用声明的 Connector/管理侧能力，无隐藏直连消费者。
- Given 同名但不同 UID 的 Group/Namespace，或缺少 Secret/PVC 能力的连接；When 访问资源；Then 拒绝身份不匹配或返回 Unsupported，UI 不误报成功，不改走直连。
- Given 全新配置的 Connector、Group 授权和 MCP 凭证；When 执行允许的操作；Then 精确 UID 绑定与鉴权生效，缺少能力时明确拒绝，生产 E2B 仍保持禁用。
- Given M1a 安装与 API/UI；When 检查生命周期配置和后台任务；Then 无 Activity Lease 接入、消费或迁移逻辑，新的自动挂起能力在 M1c 前明确不可用。

### ORCH-04 实现 Connector 命令交付与不确定结果恢复

**优先级/阶段：** P0 / M1a。前置 ORCH-02；与 OP-04 及 ORCH-18 联合验收。

**任务：** 持久化 operationId、目标 UID/RV、请求摘要、交付状态、期限和连接所有权。仅向认证在线的 Connector 交付；区分未交付、可能已执行和结果已确认。断连后尚未交付的写入过期或需重新确认，离线拒绝新写入。响应丢失先经 Connector 读取对象核实，不能按传输重试重放写操作。D4/D7 定义迟到响应、凭证轮换和连接替换后的处理；管理请求 ID 只提供相关性。

**验收：**

- Given 写操作已执行但 ACK 丢失；When 两端重启或重复提交 response；Then 操作保持可查询并经原生观察核实，不重复执行后续业务，不宣称 exactly once。
- Given DELETE 获得 ACK、finalizer 尚在执行；When 查询结果；Then 展示已接受删除而非已清理；同名新 UID 不被旧删除操作影响。
- Given 旧连接的迟到响应或已过期未交付命令；When 新连接恢复；Then 不把旧结果应用到新操作，也不自动执行过期写入。

## P0 调用通路与启停决策

### ORCH-05 通过 Connector 调用 AgentInstance

**优先级/阶段：** P0 / M1b，关键路径。前置 ORCH-01、02、12A 与 OP-02、03、04、05、21；和 ORCH-06、09 的人工停止部分、10、11、23A 构成同一调用交付切片。

**任务：** 支持以 AgentInstance 为目标的 `/ping`、`/start`，接收 Operator 转发的 JSON/SSE、实际执行标识和错误。Operator 负责内部寻址与派发前目标校验；Orchestrator 负责业务授权、准入与结果处理。依 D4 分别调度控制命令、健康观测和长流，限制单流及总缓冲、并发和等待；处理慢客户端、流取消、连接/Operator leader 变化。只扩展现有 Connector，不引入独立 Relay 或内部地址直连。

**验收：**

- Given 仅允许 Connector 主动出站且 Orchestrator 无集群内访问；When 对授权实例进行 JSON/SSE 调用；Then 得到实时数据和实际执行标识，无逐实例外部 Route。
- Given 达到 D4 规定的长流并发且包含慢客户端；When 同时执行管理请求和 ping；Then 控制通路在约定预算内响应，缓冲受限，超额请求有明确拒绝结果。
- Given 目标执行变化、连接中断或用户提供任意 URL；When 派发或续连；Then 拒绝非法目标，断流关联原 Run，不自动重新发送 `/start`。

### ORCH-06 实现同步与流式 Run 调用记录

**优先级/阶段：** P0 / M1b。前置 ORCH-12A、15A、08A；与 ORCH-05、09 的人工停止部分、10、11、23A 联合交付，自动 Idle 不作为首次调用前置。

**任务：** 授权和输入校验后，在统一准入入口持久化 Run 与派发阶段。需要时经 08A 唤醒，等待当前执行就绪再派发。P0 提供 Run 状态查询、起止时间、原因、摘要、执行身份与 Revision，默认不保存 prompt/响应全文。同一实例首期串行，超额请求拒绝或使用有界等待；具体选择在 D5 固定。重复请求只能读取既有 Run，不能顺带重启执行或重复发起任务；结果正文留存和事件回放另行声明。

**验收：**

- Given 同一授权实例已有幂等键；When 提交相同或不同摘要；Then 分别返回同一 Run 或冲突，不产生第二次派发，非授权用户也不能通过键查询该 Run。
- Given 另一个调用占用实例或停止操作正在竞争准入；When 提交任务；Then 按 D5/D6 返回可查询的接受记录或明确拒绝，不丢失任务、不无限排队。
- Given JSON/SSE 返回或连接关闭；When 结算 Run；Then 按约定完成证据记录终态，流逐块返回，未保存的正文不被宣称可重新获取。

### ORCH-07 实现健康观测与自动空闲挂起策略

**优先级/阶段：** P0 / M1c。前置 M1b 调用记录与恢复语义；和 ORCH-08B、09 联合验收，联动 OP-03。

**任务：** 汇总所有入口的调用占用、当前执行 `/ping`、后台工作和生命周期操作，按 D6 决定自动挂起。结果不明与执行是否仍可能活动分别记录，采用 ORCH-10 的核查/处置规则。观测须绑定执行与新鲜度，健康轮询不重置业务空闲时钟。此路径无 Activity Lease 依赖；Operator leader election 和 PVC reservation Lease 保持各自职责。当前 `observedOperatingMode=false`，自动策略须等待接收方可核验的观察驱动控制契约，不把 Observed 请求重试为 Explicit。[R3] 此条不预设外显 `Idle` 的轮转或阈值。

**验收：**

- Given 当前执行仍有进行中请求或报告 HealthyBusy；When 评估自动挂起；Then 不以业务空闲为由提交停止意图。
- Given ping 超时、旧执行响应、断连或只有健康轮询；When 聚合观察；Then 缺失信号不被当成空闲，健康轮询不伪造业务活动，状态原因与观测时间可查询。
- Given 按新契约安装的平台；When 执行健康观测和启停；Then 无 Activity Lease 创建/续租/读取依赖，且 leader election 与工作区独占机制正常。

### ORCH-08 实现 operatingMode 更新与并发控制

**优先级/阶段：** P0。A / M1a 提供人工动作和调用唤醒的统一协调基础，前置 ORCH-04、12A；B / M1c 接入自动策略与排空，前置 ORCH-06、07、09。联动 OP-03、04、06。

**任务：** 所有平台启停入口使用同一准入规则、持久操作记录和 UID/RV 条件更新，统一经 Connector 提交 operatingMode。使用 scoped v2 的 read-modify-PUT，保留非当前表单负责的原生字段；当前协议不支持 PATCH。普通 `/start` 可唤醒人工/自动挂起；已提交停止时的等待与排序在 D6 固定。人工动作与授权 start 唤醒使用 Explicit 意图；自动策略须带有接收方可核验的执行/新鲜度约束并通过能力门控，RV 校验不能替代该约束。直接移除旧 Activity Lease 字段和逻辑。单副本进程重启也必须遵守持久操作约束。

**验收：**

- Given 挂起意图与新 `/start` 并发；When 二者竞争准入或触发 409；Then 不丢失已接受任务，旧停止不覆盖新唤醒，冲突后重新读取而非无条件覆盖。
- Given ping 返回后执行已替换；When 提交旧观察产生的挂起意图；Then Operator 拒绝或要求重新评估，不挂起新执行。
- Given Operator 声明 observedOperatingMode=false；When 自动策略请求观察驱动更新；Then 返回 Unsupported，不改写为 Explicit；人工动作和授权 start 按各自意图执行。

### ORCH-09 拆出停止接单与有界排空

**优先级/阶段：** P0 / M1b 交付人工停止、删除、重启的准入与有界排空；M1c 复用于自动策略。前置 ORCH-08A，与 ORCH-06、10 联合交付；自动策略联动 ORCH-07、08B，Operator 联动 OP-06、07。

**任务：** 持久化停止接单与有界排空操作，分别定义自动挂起、人工挂起、重启、删除的期限及超时处置。先阻止新派发，再等待已有请求和后台工作；取消尚未提交的自动停止、已提交停止后的请求处理均由 D6 固定。取消 HTTP 流不等于 Agent 已停止。直接管理员操作与硬截止可能绕过业务排空，要观察实际停止并归档受影响 Run，不增加 Draining 等外显状态。

**验收：**

- Given 已关闭当前执行的派发入口；When 新调用到达或 Orchestrator 重启；Then 不绕过排空门进入旧执行，操作进度可查询。
- Given 排空超时、人工强制停止或 Operator 硬截止；When 当前执行被终止；Then 按约定标记中断/结果未知和原因，不把意图 ACK 当作 Pod 已停止。
- Given 人工挂起已安全完成且访问仍授权；When 普通 `/start` 到达；Then 可请求唤醒，不被之前的排空门永久阻止。

### ORCH-10 拆出中断与未知结果处理

**优先级/阶段：** P0 / M1b 起；M1c 验证其对自动挂起的影响。前置 ORCH-01；与 ORCH-06、11、23A 联合交付，联动 OP-07。

**任务：** 区分 Interrupted、OutcomeUnknown、传输终止和活动占用。已确认停止但任务未完成可记录中断；是否被接受或副作用是否发生无法确认时保留未知，中断也不意味着无副作用。为未知结果提供有期限的核查、查询原因与授权人工处置，不永久停在 Accepted/Running。可能仍有活动时阻止自动挂起；确认旧派发已失效、无在途请求，并取得匹配当前执行的活动结束证据后，可按 D6 释放活动占用，同时保留历史结果未知。无法证明时可用有界排空/授权停止处理，不能只因计时器到期或一次 Healthy 就认定完成。

**验收：**

- Given Agent 可能已接受请求但响应丢失；When 重连、进程重启或客户端重试；Then Run 保留不确定原因，不自动重放有副作用的 `/start`。
- Given 历史 Run 结果仍未知但活动占用已按 D6 核查释放；When 后续满足挂起策略；Then 历史记录不永久锁住计算资源，且 Run 不被改写为成功。
- Given 活动仍不明或只有一个 Healthy 信号；When 核查期限到达；Then 给出可执行的处置原因，不伪造完成证据；Operator 硬生命周期仍独立生效。

### ORCH-11 拆出执行代次隔离与即时访问撤销

**优先级/阶段：** P0 / M1b。前置 ORCH-01、02、12A；与 ORCH-05 联合验证接收端约束，联动 OP-01、07、21。完整短期执行身份 ORCH-21 不作为本条前置。

**任务：** 每次派发绑定实例、Group/CR UID 和约定执行约束，记录实际执行标识；Operator 在最终转发前验证并处理内部端点缓存。Orchestrator 的一次状态读取不能代替接收端校验。准入与实际派发均核查权限，替换/删除/撤权后失效未交付任务并按 D4 预算处置旧流。旧执行结果只可关联原 Run，不能写入另一代执行。完整短期身份体系保留到 P2。

**验收：**

- Given 实例同名重建、执行更换或旧连接迟到；When 转发/接收结果；Then 身份不匹配被拒绝，不换目标重试，不污染新 Run。
- Given 用户在 Accepted 后、派发前被撤权；When worker/请求处理准备调用；Then 不执行唤醒或新调用；已打开流按约定预算处置并记录结果边界。
- Given Agent 已发生模型或工具副作用；When 撤权关闭通路；Then 不宣称断开连接撤回了副作用。

## P0 AgentInstance 持久化与续算

### ORCH-12 维护 AgentInstance 身份与恢复关联

**优先级/阶段：** P0。A / M1a 交付稳定身份、归属与当前 CR/版本关联，前置 ORCH-01 的 D1/D2；B / M2 增加保留存储关联，联动 OP-08、10。A 不等待数据恢复实现。

**任务：** 按 D1 保存实例 ID、用户/Group 归属、clusterId、Definition UID/原 Revision 和当前 CR UID；M2 再关联 Operator 的保留存储身份。创建并发、重启与 CR 重建必须可核查，SQL 不复制原生 desired/observed state。授权覆盖调用、Run 查询、恢复、数据访问和原生编辑。身份生成、初始归属和共享策略由 D1/D2 定义，不新增 Session 对象。参考 E2B 模式时去掉其专用 readiness/shutdownTime 假设。

**验收：**

- Given 两个请求并发创建同一约定业务身份；When 提交或重启恢复；Then 只有一条有效绑定，失败关联可解释，不在失败后偷偷生成另一实例。
- Given 调用者有目标实例的 Run 查询权但无原生管理权；When 查询该 Run 或尝试编辑原生对象；Then 允许授权查询、拒绝越权编辑，不把两种权限混为一谈。
- Given 仅知道其他实例 ID 或遇到同名新 Group UID；When 查询 Run、请求恢复或取得数据；Then 拒绝未授权访问，不继承旧归属。
- Given 保留期内已删除的 CR 被授权重建；When 完成独占恢复；Then 原 AgentInstance ID 对应新 CR UID 和原数据身份，历史关联仍可追溯。

### ORCH-13 实现删除后的保留与用户可见状态

**优先级/阶段：** P0 / M2。前置 ORCH-12A、12B 及 OP-08、09、11；依赖 D8 的存储所有权和保留策略。

**任务：** 删除前保存恢复关联，经 Connector 获取 Operator 确认的保留起点、期限、管理归属和可恢复原因。存储保留和 GC 完全由 Operator 执行，外部 existingClaimRef 默认不自动删除。普通删除、显式 purge、元数据/Run 留存分别定义策略和权限；不预设 7 天默认值。若经 kubectl 或硬策略删除，依赖 Operator 已持久化的保留事实进行核查，不要求 Orchestrator 必须在线捕捉删除前一刻。未知状态不能伪装成已保留或已销毁。

当前 Operator 的 persistent workspace 仅支持首次绑定和保留，尚无恢复、GC 或 purge，`retentionSeconds` 不启动倒计时。API/UI 只能展示已确认的绑定、保留和阻塞原因；完整 M2 验收等待 Operator 能力补齐。[R6]

**验收：**

- Given Orchestrator/SQL 离线或删除 ACK 已返回但 finalizer 未结束；When 查询/恢复连接；Then 不提前承诺清理完成，不缩短 Operator 已接受的保留期限。
- Given 保留期限届满或存储身份不匹配；When 使用原 ID 调用/恢复；Then 返回明确不可恢复原因，不创建空盘替代。
- Given 平台管理 PVC、external PVC 或仍有保留记录的 Group；When 删除、purge 或清理依赖；Then 仅在相应权限和 Operator 确认下推进，API/UI 区分保留、PVC 删除与物理数据销毁证据。

### ORCH-14 实现原 AgentInstance ID 恢复和执行续算

**优先级/阶段：** P0 / M2。前置 ORCH-12B、13、15A、10；联动 OP-10、11。普通挂起后的唤醒已在 M1 验收，本条补齐过期和 CR 删除后的数据恢复。

**任务：** 按原 ID、原 Revision 和存储身份请求恢复；处理执行过期、shutdownTime、CR 重建及旧写入者释放。Operator 决定绑定与执行创建，Orchestrator 保持恢复操作可查询和幂等。具体 operatingMode、Expired Condition、restartToken 使用及外显映射在 D3/D8 定义；保持原 cluster/namespace、不恢复进程内存，也不自动继续结果未知的上一 Run。

**验收：**

- Given 原工作区写入可验证数据且执行已过期或 CR 已删除；When 在保留期内授权恢复；Then 原 ID 访问到原数据及原 Revision，当前 CR/执行身份可核对。
- Given 两个恢复请求或恢复与 GC 并发；When Operator 处理独占绑定；Then 只有一个有效写入执行，不存在恢复与清理同时成功，失败原因可查询。
- Given 原 Revision、存储或 namespace 已不可用；When 恢复；Then 明确失败，不用 latest 或空盘掩盖缺失，不自动重放上一 Run。

### ORCH-15 将版本升级与自动恢复分开

**优先级/阶段：** A 为 P0 / M1a 建立版本绑定、M2 验证恢复；B 为 P1 / M3 的显式升级流程。前置 ORCH-12A；B 还依赖 ORCH-09、14，联动 OP-11、14。

**任务：** A 记录 Operator 实际接受的 Definition UID/Revision，重建时显式指定；不能用请求时的 latest 猜测最终绑定。B 提供独立升级操作，选择目标 Revision、排空、检查数据兼容性和观察替换结果。镜像 tag、Secret/ConfigMap 可变引用的限制要可见；Revision 固定不等于所有外部依赖不可变。

**验收：**

- Given Definition 发布新版本；When 旧实例恢复或重建；Then 使用原绑定 Revision，已禁止/缺失依赖明确失败，不静默升级。
- Given 用户显式选择升级或回滚；When 执行替换；Then 保留操作和实际应用版本记录，不宣称回滚代码会自动回滚应用数据。

## 分期能力：预热、UI、可观测性与可靠性

### ORCH-16 暴露 Definition 预热策略与准确状态

**优先级/阶段：** P1 / M3。前置调用与恢复基线；联动 OP-12～14、22。

**任务：** 提供 Definition/关联预热策略的 API/UI，允许配置最低 Sandbox 预热容量，例如 1；策略经 Connector 交给 Operator。分别展示 Definition 发布就绪、镜像准备、真实可分配容量与分配结果，以及新建/恢复时的存储等待原因。Prepared/Activated 仅是预热与分配观察；AgentInstance 外显状态仍为 `Active`、`Idle`、`Terminated`。Orchestrator 不自行创建池、预拉镜像或解析/挂载 PVC。

**验收：**

- Given Definition 已发布且没有 AgentInstance；When 配置/查询预热；Then 显示 Operator 确认的实际容量，Definition Ready 不被当作热实例已就绪。
- Given 镜像已缓存但恢复 PVC 仍需新建 Pod；When 观察启动过程；Then 分别显示镜像命中、Sandbox 分配与存储等待，不虚报完整 warm 命中，不增加第三个 Agent HTTP endpoint。

### ORCH-17 打通可定位的状态与调用观测

**优先级/阶段：** A 为 P0 / 随 M1a～M2 交付基础 UI、查询和诊断；B 为 P1 / M3 的聚合观测。A 前置 D3 和对应能力 API，B 依赖 A；联动 OP-15。

**任务：** A 在现有 AgentInstance 列表/详情中交付三个外显状态、当前操作、最近 Run、原因、连接/健康观测新鲜度、原 Revision 和恢复数据状态；人工挂起操作说明下次授权调用可唤醒。Run 详情可查询结果/未知原因；恢复、purge 与普通删除使用不同操作说明和权限。采用结构化配置表单，不要求用户编辑原生 JSON，不增加独立 Session 管理页。关联实例、CR、执行、runId/traceId 以便诊断，内部标识放在可展开的技术详情。B 增加启动、首字节、执行、排空和恢复的聚合指标。

**UI 实施顺序：** 先完善现有原生控制台的导航、创建/Secret 配置、筛选、故障提示与刷新体验，直接对齐新版 Restart/Upgrade、持久工作区和预热契约。随后在 ORCH-02、05、06、11 提供真实调用与 Run API 后，在实例详情增加轻量 Invoke 面板（JSON 输入、JSON/SSE 输出）与 Run 历史；按协商能力展示入口。三个外显状态跟随 D3 实现，不用原生 Ready/Suspended 猜测替代。恢复、purge 和聚合指标分别随对应后端能力交付。

**验收：**

- Given Connector 断连、原生未就绪、内部目标不可达或 Agent Busy；When 查看同一实例；Then 能区分原因和观测时间，陈旧数据不被伪装成新观测，也不额外引入 Unknown 等实例外显状态。
- Given 原 ID 处于恢复、保留到期或操作失败场景；When 用户查询详情/操作结果；Then 看到实际 Revision、存储事实及下一步处置原因，浏览器刷新不丢失已持久化操作。
- Given 启用日志/指标；When 调用含敏感输入的任务；Then 基础日志不保存 prompt/凭证，Prometheus 标签不包含每个实例或 runId，SQL 调用记录不由 Kubernetes Events 替代。

### ORCH-18 维护跨仓库联合验收

**优先级/阶段：** P0 / M0 起贯穿各阶段；作为每个切片完成条件，不是最后补做的任务。两组件共同负责，联动 OP-16、20、21。

**任务：** 直接采用选定的 Operator revision，同步 lock、五类 CRD schema（含 AgentWorkspace）、OpenAPI、Helm、RBAC、连接协议和必要安装/使用/架构文档。[R4] 更新 namespace 前缀、Namespace UID 归属契约、Restart 保持原 Revision、persistent workspace 不可变配置及存储生命周期展示；测试按新契约编写，Operator 镜像构建显式使用 Containerfile。原生/MCP 验收使用全新安装与数据，按阶段增加真实集群、断连/重启、权限和存储竞态场景，不增加旧版升级测试或兼容分支。检查全部运行路径无直连残留；状态定义和术语保持 AgentInstance。Activity Lease 专用代码直接移除，其他 Lease 保持各自职责。

**验收：**

- Given 固定两仓库版本和配置；When 执行该阶段 contract、API、UI 与真实集群场景；Then 记录各层结果和跳过项，不能以 fixture 通过替代集群可调用证明。
- Given Orchestrator 无直连网络及 kubeconfig；When 验证管理、调用、故障恢复和已有 MCP 功能；Then 仅 Connector/声明的管理侧能力生效，禁用能力有明确结果。
- Given 单副本基线或尚未验证的 CNI/存储驱动；When 更新发布范围；Then 明确限制，不因 PostgreSQL、NetworkPolicy 或 PVC 存在就声称 HA、隔离或数据销毁成立。

### ORCH-19 实现多副本协调与 Connector 所有权

**优先级/阶段：** P1 / M3，不能仅因更换数据库提前开放。前置 ORCH-04、08、12、23A；与 OP-04/21 联合验证。

**任务：** 在 P0 单副本完成后，分别处理 AgentInstance 操作排他、连接 owner、Run dispatch 领取与失效恢复；采用可验证的数据库条件更新和单调 fencing。旧 owner 失联后，即使恢复执行，也不能继续提交旧操作。必要时在 OP-01/04 的控制契约中增加被接收方校验的代次。

**验收：** Given 双副本竞争、旧 owner 暂停后恢复、数据库短断连或 Connector 重归属；When 领取操作和派发；Then 接收方拒绝旧 owner，不能双派发/双恢复，全部故障场景通过后才解除单副本限制。

### ORCH-23 为已接受调用增加持久派发机制

**优先级/阶段：** A 为 P0 / M1b 的最小崩溃处理；B 为 P1 / M3 的完整 outbox/dispatch worker。A 与 ORCH-06、10 同切片，B 依赖 A；不将新消息队列设为 P0 前置。

**任务：** A 令接受记录、唯一派发资格和阶段变化可持久核查；重启后，可证明尚未派发但已无法继续的请求明确失败，可能已派发的按 ORCH-10 记未知，不遗留无限 Accepted/Running。P0 同步调用不承诺断开后仍会后台执行，不能仅凭请求 hash 重构丢失 payload。B 再引入事务性 outbox/worker 和有界重试，明确敏感请求内容的受控存储、期限、领取与派发约束；不重放未知下游调用。可参考 Hermes 的 durable run 思路，不限定 AWS 组件。[H1]

**验收：**

- Given 接受事务尚未提交时进程崩溃；When 服务恢复并检查该幂等键；Then 没有已接受 Run，也没有 Agent 派发；客户端可重新提交，平台不伪造丢失的接受记录。
- Given 接受已提交，随后在派发前、派发中或收到结果但未提交终态时崩溃；When 服务恢复；Then 持久 Run 有对应的失败/未知等可查询结果，不凭缺少 ACK 自动重发。
- Given 只有摘要且没有原 payload；When 恢复未完成记录；Then 不伪造请求内容或承诺继续执行，重复幂等键仍关联原 Run。
- Given B 已启用且接受与 outbox 原子提交；When worker 重启或重复领取；Then 处理意图不遗失，过期/撤权/未知结果遵循原授权与恢复约束，保存的敏感内容按独立策略清理。

### ORCH-24 为异步任务定义独立完成协议

**优先级/阶段：** P1 / M3，存在明确异步 Agent 接入需求时实施。前置 ORCH-23B、10。

**任务：** 在保持 Agent 两个基础 endpoint 的前提下，设计可选 adapter 的 runId、任务状态和结果持久化契约；结果可由 Orchestrator 的业务 API 提供。区分 202 接受、后台 HealthyBusy 与单个任务完成。没有完成证据的普通 Agent 继续使用同步 JSON/SSE 模式。

**验收：** Given 已协商异步能力的 Agent 返回 202 且多个任务仍在运行；When 一个任务完成、服务重启或取消发生；Then 每个 Run 按独立完成证据恢复状态，其他任务仍被计入活动，无法确认的取消保留未知原因，不能只靠 ping 推导成功。

### ORCH-25 将事件回放与重执行分开

**优先级/阶段：** P1 / M3，存在断线续看需求时实施。前置 ORCH-06、10 与独立事件留存策略；同步 SSE 回放不强制依赖 ORCH-24。

**任务：** 为需断线续看的 Agent 增加按 runId/sequence 持久化的事件流和保留策略，客户端凭游标回放；同一事件可去重。独立设计文本/工具结果的敏感数据保存策略和容量限制。

**验收：** Given 已授权用户持有 runId 和游标；When 断线后请求回放、游标过期或授权被撤销；Then 分别返回保留事件或明确拒绝，不再次调用 Agent；未保存事件的普通 SSE 不宣称可恢复。[H1]

## P2 出站策略 执行身份与模型工具治理

下列治理能力保留为 P2，在已有 MCP gateway 基础上扩展，不重建工具目录。[R1] P0 的连接认证、实例授权、执行约束、并发/缓冲限制与撤销不依赖这些治理功能。

### ORCH-20 管理出站策略及可支持性

**优先级/阶段：** P2 / M4。与 ORCH-22 的路由需求协同，联动 OP-17。

**任务：** 将业务允许的模型/工具目标编译为 Operator 能执行的策略引用，展示集群 CNI 的能力差异；提供策略审计与变更影响，避免用户绕过 broker 直连未经授权目标。

**验收：** Given 集群支持或不支持某种出站限制；When 提交策略并测试访问；Then API/UI 区分已配置与已验证执行，不把不支持/冲突规则标为已强制生效。

### ORCH-21 实现短期执行身份与撤销

**优先级/阶段：** P2 / M4。前置 ORCH-11，联动 OP-18；区别于 P0 的 Connector 连接凭证和基础执行约束。

**任务：** 签发或集成绑定 Group、AgentInstance ID、当前执行标识和 audience 的短期身份，实现轮换、校验与撤销。Agent 只获得当前执行允许的作用域，预热池不提前得到实例专属权限。

**验收：** Given 旧执行、错误 audience、跨 Group 或已撤销身份；When 发起调用；Then 按约定时限拒绝，凭证不出现在 API 列表、日志或 Run payload，预热实例没有其他用户专属身份。

### ORCH-22 实现模型 Broker 与上游凭证托管

**优先级/阶段：** P2 / M4。前置 ORCH-20、21，联动 OP-19；优先评估现有 agentgateway 可复用能力再补平台授权，不预设自研完整模型代理。

**任务：** 增加模型路由与 provider credential mediation；Agent 使用范围受限的执行身份访问 Broker，上游长期凭证保留在受控服务。模型协议适配与供应商错误映射独立于已有 MCP 工具链路。

**验收：** Given Agent 只有作用域受限的执行身份；When 调用模型、发生供应商错误或身份被撤销；Then 上游凭证不交给 Agent，调用可关联当前执行，拒绝与流式错误有可查询原因。

### ORCH-26 扩展现有 MCP 授权到 AgentInstance 与执行

**优先级/阶段：** P2 / M4。前置 ORCH-03 的 MCP 接入和 ORCH-21，联动 OP-19。

**任务：** 复用当前 target、tool allowlist、调用密钥和逐调用授权，在已有 Group UID 边界之下增加 AgentInstance/执行作用域与必要的用户委托关系。不要重建一套与现有 gateway 并行的工具目录。

**验收：** Given 同组不同实例具有不同工具授权或执行身份已失效；When 发现/调用工具或命中缓存；Then 使用同一授权规则拒绝越权，不因缓存或旧凭证继续调用。

### ORCH-27 增加模型与工具调用预算

**优先级/阶段：** P2 / M4。前置 ORCH-22、26 与可信用量来源；区别于 P0 的请求大小、并发和缓冲上限。

**任务：** 独立实现 Group/AgentInstance 的请求、并发和可计量用量预算；请求前原子预留，完成后根据可信供应商用量结算。区分硬限制、估计值和仅观测指标，并记录拒绝原因。

**验收：** Given 并发请求、失败/断流或重复用量事件；When 预留和结算预算；Then 不绕过额度、不重复扣账；无可信 token 数据时只展示明确标注的估计或观测值。

## 交付顺序与边界

| 里程碑 | Orchestrator 交付 | 完成标准 |
| - | - | - |
| M0 契约可实施 | ORCH-01、18 新契约对齐；识别 D1～D8 的各切片产物 | 给定固定版本，schema、API/UI 与测试一致；Operator invocation preview 有真实 Orchestrator 联调方案，缺失能力有明确前置；不据此宣称运行可用 |
| M1a Connector 管理与身份 | ORCH-02～04、12A、15A、08A、17A 的连接/管理部分；删除直连与 Activity Lease 代码 | 给定全新安装且无 Orchestrator 直连权限/网络，管理、归属核验和 MCP 接入可用；稳定 ID、版本绑定和人工动作已具备；管理能力缺口已补齐，无旧版迁移要求 |
| M1b 可调用 AgentInstance | ORCH-05、06、09 的人工停止部分、10、11、23A、17A 的调用部分 | 给定人工挂起实例，授权普通 start 经 Connector 唤醒并完成 JSON/SSE；停止/删除/重启准入、身份替换、撤权和断流通过；已接受 Run 的各崩溃窗口有可查询结果，未接受请求不派发；长流不阻塞管理 |
| M1c 自动启停闭环 | ORCH-07、08B、09 的自动策略部分、17A 的策略部分 | 给定 Busy、旧观察、停止竞争和失联，按 D6 安全决策；自动挂起和下一次调用唤醒通过；不恢复 Activity Lease 依赖，其他 Lease 不受影响 |
| M2 可恢复 AgentInstance | ORCH-12B、13、14、15A 的恢复部分、17A 的保留/恢复部分 | 给定保留期内删除或过期实例，原 ID/Revision/数据恢复成功；GC 与恢复独占、到期拒绝及依赖删除通过；不自动重放未知 Run |
| M3 运行完善 | ORCH-16、15B、17B、19、23B～25 按需拆分 | 给定对应需求，预热、显式升级、HA、持久派发、异步和回放分别通过自身验收；不要求它们一起发布 |
| M4 高级治理 | ORCH-20～22、ORCH-26～27 | 出站限制、短期身份、模型 Broker、工具授权与预算分别验收 |

ORCH-18 贯穿全部里程碑，ORCH-17A 随对应能力交付，不等到 M3 才排查连接或调用问题。M1a 之后，M1b 是首个可调用的纵向切片；M1c 再增加自动策略，M2 完成首版承诺的数据恢复。仅完成 Connector CRUD 不能宣称 Agent 可调用，仅存在 PVC 不能宣称任务可自动续跑。

依赖以阶段和明确子项为准：ORCH-06 依赖 08A 的协调基础，与 09 的人工停止部分共用同一个准入规则；07 消费调用记录，08B 再接自动策略，避免把 06 与完整 08 写成互相阻塞。05/06/09/10/11/23A 的调用期范围共同验收，不拆成分别宣称“调用成功”的孤立交付。每阶段都同时检查 API、UI 能力显隐、全新安装和声明支持的功能。

## 交付风险与复评触发

| 风险 | 可观察的预警 | 必须落实的处理 | 对应条目 |
| - | - | - | - |
| 管理通路被长流占满 | 多条 SSE 或慢客户端使 CRUD/ping 超过 D4 预算 | 调用能力独立调度、有界缓冲和过载拒绝；先通过 OP-21 联合验证再扩并发 | ORCH-02、05、18 |
| Connector 接入仍残留直连 | native API 已使用 Connector，但 MCP/后台核查仍访问 Kubernetes | 全消费者清单和无直连网络验收；MCP 从管理侧配置凭证，残留路径阻止 M1a 完成 | ORCH-03、18 |
| 普通调用者绕过实例归属 | 调用 API 拒绝，但原生编辑/工作区引用可取得其他实例数据 | D2 统一调用与管理信任边界，加入同组越权场景 | ORCH-12A、03、11 |
| 断流导致永久占用或重复副作用 | Run 长期 Accepted/Running、反复发送同一请求、历史未知阻止全部挂起 | P0 崩溃核查、派发资格和活动占用分离；人工处置有明确权限/原因 | ORCH-06、10、23A、07 |
| 恢复使用新版本或空盘 | Definition 更新后恢复内容不同，或同名 PVC 被重新认领 | 原 Revision/存储身份核对，GC 与重绑定独占；缺失明确失败 | ORCH-12B～15A、OP-08～11 |
| UI 把观察缺失当真实状态 | 断连后显示新的 Idle/Terminated 或新增第四状态掩盖问题 | 仅由 D3 映射三个外显状态，单独展示陈旧/不可观测原因 | ORCH-01、17A |

风险是否出现由上述测试和运行证据判断，不凭打分推测发生概率。完成 backlog 修订不表示这些风险已在实现中消除；当前实施状态仍为待实施。

与 AWS 对比时，AgentInstance 对应 AgentCore Runtime Session 的实例能力；该对应关系仅用于产品对照。当前范围是 AgentInstance 管理、调用、恢复、Gateway 与 Kubernetes 执行闭环。AgentCore Memory、独立 Browser/Code Interpreter 与评测平台等作为后续产品路线。

## 实现入口与依据

分析基线：Orchestrator `979f438dd41f2212ef342f99f4583ba40104bd28`，Operator `fe4c94ae9757994ee53ce713ce71d266c1f9f610`，Hermes sample `39a9728257511e39ebfbac04dce8f4c91b185883`。Operator 工作区另有未提交改动；这里的 CRD 与 Connector 能力以该提交为基线。实现前重新核对目标分支变化。

Operator backlog（2026-10-27，含 OP-21 Connector 流式调用、OP-22 镜像预拉取）保留为设计输入。本次按 2026-10-29 源码核对管理 v2、invocation preview、保留工作区与 Definition 预热；M0 应把选定版本的契约与验收固定进两仓库。页面中的目标和源码中的 preview 均不能当作已交付的生产能力。

- [R1 当前架构与明确的功能边界](https://github.com/chizhang21/agentrally/blob/979f438dd41f2212ef342f99f4583ba40104bd28/docs/architecture.md)。描述当前直连实现，目标边界以本文为准。实现入口：`orchestrator/internal/clusters/clients.go`、`nativeapp/application.go`、`httpapi/native.go`、`httpapi/router.go`、`toolgateway/`。

- [R2 当前发布范围与单副本限制](https://github.com/chizhang21/agentrally/blob/979f438dd41f2212ef342f99f4583ba40104bd28/SUPPORT.md)。

- [R3 Operator Connector 管理契约](https://github.com/chizhang21/agentrally-operator/blob/fe4c94ae9757994ee53ce713ce71d266c1f9f610/docs/outbound-connector.md)：当前传输路径、scoped management v2、能力矩阵、执行观测和响应不确定性。

- [R4 Orchestrator 当前 Operator pin](https://github.com/chizhang21/agentrally/blob/979f438dd41f2212ef342f99f4583ba40104bd28/tests/operator.lock.json)：`1beaeca9445eb70bacc2110fb988449cebba8e44`。当前四类 schema 与上述 Operator 基线均有差异；直接更新 pin、schema、实现和测试，不保留旧版兼容路径。

- R5 当前直连与权限消费者：[MCP Secret 凭证读取](https://github.com/chizhang21/agentrally/blob/979f438dd41f2212ef342f99f4583ba40104bd28/orchestrator/internal/toolgateway/service.go)、[E2B 后台核查](https://github.com/chizhang21/agentrally/blob/979f438dd41f2212ef342f99f4583ba40104bd28/orchestrator/internal/e2b/reconcile.go)、[Group 授权下的原生资源操作](https://github.com/chizhang21/agentrally/blob/979f438dd41f2212ef342f99f4583ba40104bd28/orchestrator/internal/httpapi/native.go)。用于定位替换或删除的代码，不要求保留历史元数据，也不表示要恢复生产 E2B。

- R6 Operator 当前能力边界：[invocation preview](https://github.com/chizhang21/agentrally-operator/blob/fe4c94ae9757994ee53ce713ce71d266c1f9f610/docs/invocation-protocol.md)、[管理能力 fixture](https://github.com/chizhang21/agentrally-operator/blob/fe4c94ae9757994ee53ce713ce71d266c1f9f610/tests/fixtures/connector/management-v1-v2.json)、[保留工作区与预热](https://github.com/chizhang21/agentrally-operator/blob/fe4c94ae9757994ee53ce713ce71d266c1f9f610/docs/usage.md)。scoped 创建、观察驱动启停、生产调用和数据恢复分别按自身能力与验收门控。

- [A1 AWS AgentCore HTTP 协议](https://docs.aws.amazon.com/bedrock-agentcore/latest/devguide/runtime-http-protocol-contract.html)：JSON/SSE、Healthy/HealthyBusy 和状态变化时间。上文业务契约借鉴它，新增幂等与错误类型是 AgentRally 自己的设计。

- [A2 AWS AgentCore Runtime Session](https://docs.aws.amazon.com/bedrock-agentcore/latest/devguide/runtime-sessions.html)：用于产品能力对照；AgentRally 的领域名称统一为 AgentInstance。

- [H1 Hermes sample 架构](https://github.com/aws-samples/sample-hermes-agents-on-agentcore/blob/39a9728257511e39ebfbac04dce8f4c91b185883/docs/ARCHITECTURE.md)及[隔离说明](https://github.com/aws-samples/sample-hermes-agents-on-agentcore/blob/39a9728257511e39ebfbac04dce8f4c91b185883/docs/ISOLATION.md)：使用其 durable run、恢复和边界分析思路，不把样例视为生产隔离证明。
