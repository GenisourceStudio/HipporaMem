# Hippora — 系统总体架构

**文档版本：** v1.0  
**文档状态：** 架构基线草案  
**架构方向：** Modular Cognitive Engine  
**适用版本：** 单机开源版

---

## 1. 文档目标

本文定义 Hippora 的总体系统架构，包括：

- 系统分层。
- 核心模块。
- 模块职责。
- 模块间依赖。
- 数据流。
- 模型抽象。
- 存储抽象。
- 异步处理。
- 本地服务与多 Agent 接入边界。
- 演进策略。

目标是建立一套轻量、可维护的个人本地记忆服务，让多个 Agent 共享同一记忆空间，同时避免引入当前不需要的分布式系统复杂度。

## 2. 架构设计原则

### 2.1 Modular Monolith First

初期采用模块化单体架构。

不在第一阶段拆分微服务。

模块之间通过明确接口交互，避免形成不可维护的代码耦合。

### 2.2 Cognitive Core Independence

Cognitive Core 不依赖：

- SQLite。
- PostgreSQL。
- 某个特定 LLM Provider。
- 某个 Embedding Provider。
- 某个 Agent Runtime。
- 某个前端框架。

### 2.3 One Local Core, Multiple Agent Clients

多个本地 Agent 连接同一个 Hippora 服务，共享一份个人记忆空间。

Agent 适配器负责协议与输入格式转换；记忆可见范围由 Scope 决定，而不是由 AgentID 自动隔离。

### 2.4 Online and Background Separation

低延迟检索与耗时的记忆处理任务必须隔离。

### 2.5 Evaluation Built-in

评测能力应从第一阶段进入系统设计，而不是等到产品完成后再补充。

## 3. 系统分层

建议分为四个主要层次：

```text
+------------------------------------------------------+
|                 Integration Layer                    |
|                                                      |
|       Agent SDK / API / MCP / Agent Adapters          |
+------------------------------------------------------+
|                  Cognitive Layer                     |
|                                                      |
|  Formation | Management | Association | Retrieval    |
|  Consolidation | Evolution | Context Assembly        |
+------------------------------------------------------+
|               Infrastructure Layer                   |
|                                                      |
|  Storage Port | Model Adapter | Embedding Adapter    |
|  Indexing | Job Processing | Observability            |
+------------------------------------------------------+
|                 Deployment Layer                     |
|                                                      |
|       Local Hippora Runtime                        |
|       SQLite Adapter / Local Workers               |
+------------------------------------------------------+
```

## 4. 核心模块

### 4.1 Integration Layer

负责 Hippora 与外部 Agent 的交互。

模块：

- HTTP API
- MCP Server
- SDK
- Agent Adapter
- Request / Scope Validation

职责：

- 接收外部请求。
- 验证调用身份。
- 转换输入格式。
- 调用 Cognitive Core。
- 返回标准结果。

Integration Layer 不应包含核心记忆判断逻辑。

### 4.2 Cognitive Core

Hippora 的核心领域层。

模块：

**Memory Formation**

负责从经验中生成记忆候选。

**Memory Management**

负责记忆 CRUD、版本和状态管理。

**Memory Association**

负责实体和记忆之间的关联。

**Memory Retrieval**

负责多路检索和候选融合。

**Memory Consolidation**

负责跨会话整合和知识抽象。

**Memory Evolution**

负责强化、衰减、冲突、替代和遗忘。

**Context Assembly**

负责构建 Agent 可消费的上下文。

**Cognitive Evaluation**

负责认知能力评测。

### 4.3 Infrastructure Layer

提供通用技术能力。

模块：

- Storage Abstraction
- Model Adapter
- Embedding Adapter
- Indexing Adapter
- Job Queue
- Cache
- Observability
- Configuration
- Migration

Infrastructure 不应反向定义 Cognitive Core 的领域语义。

### 4.4 Local Runtime Layer

提供个人电脑上的运行环境：

- 本地 HTTP API。
- MCP stdio Server。
- SQLite 数据库。
- 本地 Worker 与后台任务表。
- 可配置的本地或外部模型适配器。
- 本地日志、健康检查和备份恢复。

## 5. 依赖关系

```mermaid
flowchart TD
    A[Agent / External Application] --> B[API / MCP / SDK]
    B --> C[Application Services]
    C --> D[Cognitive Core]

    D --> E[Memory Formation]
    D --> F[Memory Management]
    D --> G[Memory Retrieval]
    D --> H[Memory Evolution]
    D --> I[Context Assembly]
    D --> J[Consolidation]

    E --> K[Model Port]
    G --> L[Search Port]
    H --> K
    J --> K
    I --> L

    F --> M[Repository Port]
    G --> M
    H --> M
    J --> M

    K --> N[Model Adapter]
    L --> O[Search Adapter]
    M --> P[Storage Adapter]

    N --> Q[LLM / Embedding Providers]
    O --> R[FTS / Vector Index]
    P --> S[SQLite Database]
```

架构约束：

- Core 依赖 Port。
- Adapter 实现 Port。
- 不允许 Core 直接调用具体数据库客户端。
- 不允许 Core 直接绑定某个模型 SDK。
- Adapter 不应把数据库特有行为泄露到领域层。

## 6. Application Layer

建议增加 Application Services 作为业务用例编排层。

示例：

- IngestEventUseCase
- CreateMemoryUseCase
- UpdateMemoryUseCase
- DeleteMemoryUseCase
- RetrieveMemoryUseCase
- BuildContextUseCase
- ConsolidateMemoryUseCase
- RunEvaluationUseCase

Application Layer 负责：

- 调用多个领域服务。
- 控制事务边界。
- 调度后台任务。
- 处理业务用例。
- 返回标准结果。

复杂语义规则仍属于 Cognitive Core，不应全部堆进 Application Service。

## 7. Storage Abstraction

建议定义：

- MemoryRepository
- MemoryVersionRepository
- SourceRepository
- EventRepository
- EntityRepository
- RelationRepository
- JobRepository
- EmbeddingRepository
- TransactionManager

首版只实现实际需要的接口。

不要为了理论上的通用性抽象大量当前用不到的数据库功能。

## 8. Model Abstraction

建议建立统一 Model Adapter。

主要能力：

- Chat Completion
- Structured Output
- Embedding
- Token Usage
- Model Metadata
- Provider Capability Discovery

建议增加 Model Router：

根据任务类型选择模型。

例如：

| 任务 | 模型策略 |
|---|---|
| 简单候选提取 | 低成本模型 |
| 分类 | 规则或低成本模型 |
| 复杂去重 | 按需升级模型 |
| 冲突解释 | 较强模型 |
| Consolidation | 根据质量要求选择模型 |
| Embedding | 独立配置 |

模型路由策略应可配置，并通过评测决定，而不是将模型选择写死在领域代码中。

## 9. 异步任务架构

需要异步执行的任务：

- Memory Extraction
- Embedding Generation
- Semantic Deduplication
- Conflict Analysis
- Consolidation
- Index Update
- Expiration
- Cleanup

### Desktop

初期可以使用本地数据库任务表和 Worker。

不必引入 Redis、Kafka 或独立消息中间件。

### Local Worker

使用 SQLite 任务表与本地 Worker。只有在真实吞吐量和可靠性需求证明必要时，才评估增加额外的本地任务基础设施。

## 10. 在线与后台处理边界

### Online Path

```text
Request
  |
Authentication
  |
Scope Validation
  |
Retrieval
  |
Ranking
  |
Context Assembly
  |
Response
```

目标：稳定、低延迟、可预测。

### Background Path

```text
Event
  |
Queue
  |
Formation
  |
Validation
  |
Candidate Resolution
  |
Persistence
  |
Embedding / Indexing
```

目标：可靠、可重试、可观测。

在线检索不能依赖后台任务全部处理完成。

当记忆尚未完成向量索引时，可以根据产品策略通过精确查询或全文索引提供降级结果。

## 11. API 与 MCP

建议提供统一的核心能力接口。

第一阶段重点：

- ingest_event
- create_memory
- get_memory
- update_memory
- delete_memory
- search_memories
- build_context

API 与 MCP 应共享相同的 Application Services。

不能为 API 和 MCP 各自维护一套不同的记忆业务逻辑。

## 12. Security Architecture

安全能力应覆盖所有层。

本地版安全边界以个人电脑和本地服务为中心：

- HTTP API 默认只绑定回环地址，不作为公共网络服务暴露。
- MCP 通过 stdio 由本地 Agent 启动和连接。
- 所有检索路径都必须执行 Scope 过滤。
- 删除后的记忆不得通过关键词、向量、精确 ID 或实体检索重新出现。
- API Key、模型密钥等本地配置不得写入日志。
- AgentID 是来源元数据，不是安全认证凭据；Agent-private 是逻辑可见范围，不应被误认为抵御本机恶意进程的安全沙箱。

## 13. Observability

建议统一记录：

### Application Metrics

- Request Count
- Error Rate
- Request Latency

### Cognitive Metrics

- Extraction Success Rate
- Candidate Acceptance Rate
- Duplicate Rate
- Conflict Rate
- Retrieval Quality
- Context Token Usage

### Infrastructure Metrics

- Database Latency
- Indexing Delay
- Job Queue Depth
- Worker Failure Rate
- Model Latency
- Model Cost

### Local Safety Metrics

- Scope Violation Attempts
- Invalid Scope Requests
- Deletion Processing Status

日志默认不记录完整私密对话。

## 14. 个人记忆空间与 Scope 边界

| 范围 | 语义 | 检索可见范围 |
|---|---|---|
| Personal / Global | 用户长期事实、偏好与习惯 | 同一实例中的所有已接入 Agent |
| Project | 特定项目的知识和决策 | 当前 Project 上下文中的 Agent |
| Agent-private | 明确限定给一个 Agent 的信息 | 指定 Agent |

AgentID 用于追溯记忆来源和标识检索请求的 Agent，不自动形成数据隔离。所有检索 Adapter 必须对 Personal、Project 和 Agent-private 采用一致的可见性规则。

## 15. 技术选型原则

当前不应将所有技术栈提前冻结。

建议按照以下原则选择：

1. 优先考虑 Mac 本地开发体验。
2. 优先选择成熟、易维护的组件。
3. 优先模块化单体。
4. 不因尚未存在的云端部署需求提前建设分布式系统。
5. 不让数据库技术决定领域模型。
6. 不让某个 LLM Provider 决定认知流程。
7. 使用 Stage 0 实验数据支持关键技术决策。

## 16. 架构演进

### Stage 0 — 技术验证

验证：

- SQLite。
- Storage Port。
- FTS。
- Vector Retrieval。
- Model Adapter。
- LLM Pipeline。
- Background Worker。
- API / MCP。
- 多 Agent 共享同一份本地个人记忆空间。

### Stage 1 — Memory Foundation

建立：

- 模块化核心架构。
- SQLite Adapter。
- 基础检索。
- 记忆形成。
- Context Assembly。
- 基础 Inspector。
- 评测框架。

### Stage 2 — Memory Intelligence

增加：

- 冲突处理。
- 关系管理。
- 生命周期策略。
- 版本管理。
- 更新提案。

### Stage 3 — Knowledge Consolidation

增加：

- 跨会话整合。
- 经验提取。
- 知识抽象。
- 记忆网络优化。

### Stage 4 — Cognitive Intelligence

增加：

- 多跳检索。
- 动态上下文组装。
- 自适应策略。
- 高级认知评测。

### Stage 5 — Personal Cognitive Experience

在核心记忆能力稳定后，再评估面向个人用户的本地体验增强，例如更完善的 Inspector、Agent 接入管理、数据备份和记忆维护工具。该阶段不引入账号、组织、租户或计费系统。

## 17. 架构风险

| 风险 | 解决策略 |
|---|---|
| 过度抽象 | 只建立当前必要的 Port |
| 过早微服务化 | 先采用模块化单体 |
| LLM 调用过多 | Rules-first 与模型分级 |
| 检索延迟过高 | 在线与后台隔离 |
| 数据库耦合 | Storage Adapter |
| 记忆错误覆盖 | 版本和冲突处理 |
| 删除后重新出现 | 删除标记与任务校验 |
| Scope 越权 | 多层权限校验 |
| 评测不足 | 建立固定评测集 |

## 18. 总体架构结论

Hippora 应采用：

**模块化单体 + 领域驱动设计 + Ports and Adapters + 异步任务处理。**

其核心是一个与数据库、模型提供商和 Agent Runtime 解耦的 Cognitive Core。

单机开源版是当前唯一产品形态：一个本地用户、一份个人记忆空间、多个 Agent 客户端。首版架构的目标不是追求复杂度，而是以低成本建立可靠的 Memory Foundation，并为后续个人认知能力演进保留清晰边界。