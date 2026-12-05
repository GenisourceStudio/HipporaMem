# Hippora — 架构决策记录（ADR）

**文档版本：** v1.0  
**文档状态：** 决策基线草案  
**用途：** 记录架构选择、决策依据、影响及待验证事项

---

## 1. ADR 管理规范

ADR（Architecture Decision Record）用于记录 Hippora 的重要架构决策。

每份 ADR 至少包含：

- 决策编号。
- 决策标题。
- 状态。
- 背景。
- 决策内容。
- 备选方案。
- 决策理由。
- 影响。
- 验证方式。

### 1.1 ADR 状态

| 状态 | 含义 |
|---|---|
| Proposed | 提议中 |
| Accepted | 已接受 |
| Rejected | 已拒绝 |
| Superseded | 已被新决策替代 |
| Deprecated | 已废弃 |

### 1.2 决策等级

**产品战略决策：** 决定产品方向和边界。

**架构决策：** 决定模块、依赖和技术结构。

**技术选型决策：** 决定具体技术实现。

**待验证假设：** 尚未通过实验确认的方案。

---

## 2. ADR-001：产品定位为 Cognitive Engine

**状态：** Accepted

### 背景

Hippora 最初围绕 AI Agent Memory 展开，但长期产品愿景不应仅局限于记忆存储。

### 决策

Hippora 定位为：

**面向 AI Agent 的 Cognitive Engine（认知引擎）。**

英文定位：

AI Cognitive Infrastructure for AI Agents.

### 产品核心能力

- Remember
- Learn
- Associate
- Consolidate
- Evolve
- Retrieve
- Contextualize

Memory 是首个核心能力，但不是长期产品的全部。

### 影响

- 产品架构需要支持记忆以外的认知能力演进。
- 初期仍然聚焦 Memory Foundation。
- 不建设完整 Agent Runtime。
- 不承担 Planning、Tool Execution 等职责。

---

## 3. ADR-002：项目名称暂定为 Hippora

**状态：** Proposed

### 背景

项目需要一个能够体现大脑、认知和记忆启发，同时又具有独立软件品牌感的名称。

### 决策

暂定使用 **Hippora**。

名称灵感来自 Hippocampus（海马体）。

### 影响

- 文档和工程暂时统一使用 Hippora。
- 名称仍属于暂定状态。
- 商标、域名、公司名称和开源仓库名称尚未验证。

---

## 4. ADR-003：采用模块化单体架构

**状态：** Accepted

### 背景

首版需要控制工程复杂度，同时为长期扩展保留模块边界。

### 决策

采用 Modular Monolith。

### 拒绝方案

首版直接拆分微服务。

### 理由

- 当前没有明确的独立扩缩容需求。
- 微服务增加部署、通信和运维成本。
- 模块化单体可以保持清晰边界。
- 后续可以根据实际负载拆分模块。

### 影响

- 模块之间通过接口交互。
- 不允许任意跨模块访问内部实现。
- 需要建立模块级测试。

---

## 5. ADR-004：Cognitive Core 与基础设施解耦

**状态：** Accepted

### 背景

Hippora 需要支持 Desktop 和 SaaS 两种形态，并允许更换数据库和模型提供商。

### 决策

Cognitive Core 不直接依赖：

- SQLite。
- PostgreSQL。
- 特定 LLM SDK。
- 特定 Embedding Provider。
- Agent Runtime。

采用 Ports and Adapters 设计。

### 影响

- 建立 Storage Port。
- 建立 Model Port。
- 建立 Embedding Port。
- 建立 Search Port。
- 具体技术通过 Adapter 实现。

---

## 6. ADR-005：Desktop 首版使用 SQLite

**状态：** Accepted

### 背景

Desktop 是首个产品形态，需要本地部署、低维护成本和简单数据管理。

### 决策

Desktop 首版采用 SQLite。

### 理由

- 单机运行。
- 部署简单。
- 无需额外数据库服务。
- 适合初期数据规模。
- 支持事务和索引。

### 约束

SQLite 只是存储适配器，不是 Cognitive Core 的依赖。

### 待验证

- 中文 FTS。
- 向量检索。
- 并发写入。
- 大数据量性能。
- 备份和迁移。

---

## 7. ADR-006：SaaS 使用独立服务端数据库

**状态：** Accepted（架构原则）；数据库选型 Proposed

### 背景

SaaS 需要支持多租户、并发访问和服务端运营。

### 决策

SaaS 不直接复用 Desktop 的数据库部署方式，而采用独立服务端数据库架构。

PostgreSQL 是当前候选方案。

### 影响

- SaaS 使用独立 Storage Adapter。
- 数据库选型需要进行多租户和性能验证。
- Desktop 与 SaaS 共享领域模型和核心认知逻辑。

### 未冻结事项

- 是否采用 PostgreSQL。
- 是否使用 pgvector。
- 是否采用共享 Schema。
- 是否使用 Row-Level Security。

---

## 8. ADR-007：Desktop 与 SaaS 共享领域模型和 Cognitive Core

**状态：** Accepted

### 背景

两种产品形态的认知能力应保持一致。

### 决策

共享：

- Domain Model。
- Cognitive Core。
- Formation Logic。
- Retrieval Logic。
- Lifecycle Logic。
- Context Assembly。
- Evaluation Logic。

独立：

- Storage Adapter。
- Identity。
- Tenant Management。
- Billing。
- Deployment。
- Admin Console。

### 影响

必须建立清晰的领域层和部署层边界。

---

## 9. ADR-008：存储层采用可适配架构

**状态：** Accepted

### 背景

产品需要适配 Desktop 与 SaaS 不同数据库。

### 决策

建立 Storage Abstraction。

### 原则

- 以领域操作定义 Repository。
- 不复制数据库厂商 API。
- 不为未使用的能力过度抽象。
- 允许不同 Adapter 具有不同内部实现。

### 影响

首版只实现 SQLite Adapter，不要求同时支持多种数据库。

---

## 10. ADR-009：Memory 使用双轴分类体系

**状态：** Accepted

### 背景

早期记忆分类容易混合认知功能与内容语义。

### 决策

采用两个独立维度。

**Cognitive Type：**

- Working
- Episodic
- Semantic
- Procedural
- Relational

**Content Category：**

- Preference
- Project Fact
- Decision
- Lesson
- Procedure
- Task Summary
- Goal
- Constraint
- Profile Fact

### 影响

- 数据库分别保存两个字段。
- 分类评测分别计算。
- 不允许将两组类型混成一个枚举。

---

## 11. ADR-010：记忆形成采用 Rules-first + LLM Pipeline

**状态：** Accepted

### 背景

如果每条事件都经过多个 LLM 调用，会产生较高成本和延迟。

### 决策

采用：

Rules Filtering → LLM Structured Extraction → Validation → Candidate Resolution → Persistence。

### 规则优先负责

- 格式检查。
- 幂等。
- 权限。
- 简单过滤。
- 哈希去重。
- 时间和状态校验。

### LLM 负责

- 候选记忆提取。
- 复杂分类。
- 语义重复判断。
- 冲突解释。
- 复杂关系识别。
- 知识整合。

### 影响

- LLM 调用按任务选择。
- 支持模型路由。
- 支持异步处理。
- 必须记录质量、成本和延迟。

---

## 12. ADR-011：在线检索与后台记忆处理隔离

**状态：** Accepted

### 背景

Extraction、Embedding 和 Consolidation 可能耗时较长，不能阻塞 Agent 的实时上下文请求。

### 决策

分为：

Online Path：

- Retrieval。
- Ranking。
- Context Assembly。

Background Path：

- Extraction。
- Deduplication。
- Embedding。
- Consolidation。
- Indexing。

### 影响

- Desktop 使用本地 Worker。
- SaaS 使用服务端任务系统。
- 任务需要幂等、重试和恢复。
- 检索必须能处理索引尚未更新的情况。

---

## 13. ADR-012：API、MCP 与 SDK 共享业务逻辑

**状态：** Accepted

### 背景

Hippora 需要支持多种 Agent 接入方式。

### 决策

HTTP API、MCP 和 SDK 共享 Application Services。

### 影响

- API 与 MCP 不能分别实现记忆逻辑。
- SDK 只是客户端封装。
- Tool Schema 和 API Contract 需要版本管理。

---

## 14. ADR-013：原始对话默认不复制

**状态：** Accepted

### 背景

原始对话可能包含大量私人信息，复制全部内容会增加存储和隐私风险。

### 决策

默认保存：

- 结构化记忆。
- 来源索引。
- 必要证据位置。
- 处理元数据。

默认不复制全部原始对话。

### 影响

- Source Reference 需要稳定。
- 来源失效需要可识别。
- 用户可配置是否保留额外证据。
- 来源不可访问时不能伪造完整溯源。

---

## 15. ADR-014：采用 Evaluation-driven Development

**状态：** Accepted

### 背景

记忆系统的质量无法通过简单功能演示判断。

### 决策

所有核心认知能力必须建立可重复评测。

### 重点指标

- Extraction Precision / Recall / F1。
- Duplicate Detection Accuracy。
- Conflict Resolution Accuracy。
- Retrieval Precision@K / Recall@K。
- MRR / nDCG。
- Temporal Accuracy。
- Deletion Correctness。
- Scope Isolation。
- Latency / Cost。

### 影响

- Stage 0 必须建立评测集。
- 每次模型或策略变更需要回归测试。
- 不以主观演示效果作为唯一质量标准。

---

## 16. ADR-015：首版采用 Agent-agnostic 接入

**状态：** Accepted

### 背景

Hippora 需要服务多个 Agent，而不是绑定某一个 Agent 产品。

### 决策

首版使用统一 HTTP API 和 MCP 作为基础接入方式。

Agent Adapter 负责不同 Agent 的事件格式适配。

### 影响

- 不在 Cognitive Core 中硬编码 Agent 类型。
- Agent 专属功能放在 Adapter。
- 新 Agent 接入不应要求修改核心领域模型。

---

## 17. ADR-016：首版采用本地任务表和 Worker

**状态：** Proposed

### 背景

Desktop 需要执行异步任务，但当前没有引入独立消息中间件的必要。

### 决策建议

使用 SQLite Job Table + Local Worker。

### 优点

- 部署简单。
- 无需额外服务。
- 任务状态可持久化。
- 支持应用重启恢复。

### 待验证

- 并发执行。
- 锁定机制。
- 任务积压。
- 失败重试。
- 数据库锁竞争。

---

## 18. ADR-017：首版采用 Hybrid Retrieval

**状态：** Proposed

### 背景

单一向量检索不能充分覆盖精确关键词、实体和时间查询。

### 决策建议

采用：

- Exact Lookup
- Keyword Retrieval
- Vector Retrieval

后续根据需求增加 Entity Retrieval 和 Temporal Retrieval。

候选融合先验证 RRF。

### 待验证

- 中文 FTS 表现。
- Embedding 模型质量。
- RRF 与加权融合对比。
- 检索延迟和成本。
- Context Relevance。

---

## 19. 当前决策状态总表

| ADR | 决策主题 | 状态 |
|---|---|---|
| ADR-001 | Cognitive Engine 定位 | Accepted |
| ADR-002 | Hippora 命名 | Proposed |
| ADR-003 | 模块化单体 | Accepted |
| ADR-004 | Cognitive Core 解耦 | Accepted |
| ADR-005 | Desktop 使用 SQLite | Accepted |
| ADR-006 | SaaS 独立服务端数据库 | 原则 Accepted，具体选型 Proposed |
| ADR-007 | Desktop / SaaS 共享核心 | Accepted |
| ADR-008 | Storage Abstraction | Accepted |
| ADR-009 | 双轴记忆分类 | Accepted |
| ADR-010 | Rules-first + LLM Pipeline | Accepted |
| ADR-011 | 在线与后台隔离 | Accepted |
| ADR-012 | API / MCP / SDK 共享业务逻辑 | Accepted |
| ADR-013 | 原始对话默认不复制 | Accepted |
| ADR-014 | Evaluation-driven Development | Accepted |
| ADR-015 | Agent-agnostic | Accepted |
| ADR-016 | 本地任务表 + Worker | Proposed |
| ADR-017 | Hybrid Retrieval | Proposed |

## 20. ADR 更新规则

以下情况必须更新 ADR：

- 数据库选型发生变化。
- 核心领域模型发生变化。
- 引入新的基础设施。
- 更改 Desktop / SaaS 共享边界。
- 更改记忆分类体系。
- 更改安全和权限模型。
- 更改 Agent 接入方式。
- 重大性能优化改变架构边界。

ADR 一旦被新决策替代，应保留历史记录，不直接删除。