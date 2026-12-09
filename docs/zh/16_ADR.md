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

Hippora 是运行在个人电脑上的本地记忆基础设施，需要支持多个 Agent 接入，并允许更换模型与检索提供商。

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

## 6. ADR-005：单机版使用 SQLite

**状态：** Accepted

### 背景

单机版面向个人用户，需要本地部署、低维护成本和简单数据管理。

### 决策

单机开源版采用 SQLite，作为唯一内置支持的数据库。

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
- 本地备份与恢复。

---

## 7. ADR-006：单机版使用 SQLite 作为唯一内置数据库

**状态：** Accepted

### 背景

Hippora 单机开源版运行在一个个人用户的电脑上，多个 Agent 连接同一个本地服务。

### 决策

单机版使用 SQLite 保存一份本地个人记忆空间。SQLite 是当前产品唯一内置支持的数据库。

### 影响

- Cognitive Core 通过 Storage Port 与 SQLite Adapter 解耦。
- 不为当前产品范围之外的云端部署预建其他数据库 Adapter。
- 本地备份、恢复和 Schema 初始化属于基础能力。
- 不提供旧原型数据库的数据迁移。

---

## 8. ADR-007：单用户记忆空间支持多 Agent 共享

**状态：** Accepted

### 背景

用户会在同一台电脑上使用多个 AI Agent，需要让个人记忆能够跨 Agent 复用，同时保持项目和 Agent 专属信息的边界。

### 决策

一个本地用户对应一份个人记忆空间，多个 Agent 连接同一个 Hippora 实例。记忆可见范围由 ScopeType 区分：

- Personal / Global：对同一实例中的所有 Agent 共享。
- Project：对处于同一 Project 上下文的 Agent 可见。
- Agent-private：仅对指定 Agent 可见。

AgentID 用于来源追踪和标识请求主体，不作为默认隔离条件。

### 影响

- Core、Repository 和 Retrieval Adapter 必须统一执行 Scope 可见性规则。
- 个人全局记忆跨 Agent 共享。
- 不引入 Owner、Tenant、Workspace 或组织权限层级。

## 9. ADR-008：存储层采用可适配架构

**状态：** Accepted

### 背景

单机版使用 SQLite，但领域核心不应直接依赖具体 SQL 实现。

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
- 单机版使用 SQLite 任务表和本地 Worker。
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

**状态：** Accepted（Stage 0 实测验证）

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

**状态：** Accepted（Stage 0 实测验证）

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

## 18b. ADR-018：中文全文检索采用 FTS5 trigram + bigram 回退

**状态：** Accepted（Stage 0 实测）

### 背景

SQLite FTS5 是 Desktop 首版候选全文索引。需验证中文检索效果。

### 实测结论

- FTS5 默认 `unicode61` 分词器**不切分中文**（整段中文视为一个 token），中文关键词检索基本失效。
- `trigram` 分词器可切分 ≥3 字中文，但 2 字词无法匹配。
- 混合中英文查询需按词分词（不能把整段拼接成无空格短语），否则 ASCII 词边界被破坏。

### 决策

- 全文索引用 FTS5 `trigram` tokenizer。
- ≥3 字中文及 ASCII 词走 FTS5 匹配。
- <3 字中文查询用 `LIKE '%词%'` bigram 回退。
- 混合查询按空白分词后 OR 组合。

### 影响

- 中文 2 字词检索走 LIKE（无索引，小数据量可接受），大规模时需评估。
- 后续若接入专业中文分词（如 jieba/结巴），可替换 tokenizer 而不改检索管线。

---

## 18c. ADR-019：向量检索首版采用本地词法向量基线

**状态：** Accepted（Stage 0 实测）

### 背景

向量检索依赖 Embedding 模型。Stage 0 实测发现 Flowrig 网关当前**不提供 embedding 模型**（`/v1/models` 无 embedding 类型，常见 embedding 模型名均不可用）。

### 决策

- 通过 `Vector Port`（`Embedder` + `VectorIndex` 可插拔接口）解耦向量实现。
- 首版用**本地词法向量**（bigram 哈希稀疏向量 + 余弦相似度，纯 Go、零依赖）作基线，先跑通混合检索 + RRF。
- 等有 embedding 模型后，替换 `Embedder` adapter 即可接入语义向量，检索管线不变。

### 影响

- 词法向量只能召回「共享词法特征」的记忆，无法做跨表述的语义匹配（如「数据存储方案」→「数据库」）。
- 需保留相似度阈值（当前 0.15）过滤弱相关候选，否则 Precision 显著下降。

---

## 18d. ADR-020：后台任务采用 DB 任务表 + 租约认领

**状态：** Accepted（Stage 0 实测）

### 背景

记忆形成（LLM 抽取）、实体提取等耗时操作须与在线检索隔离（ADR-011）。

### 决策

- Desktop 用 SQLite `jobs` 表 + 单 Worker 轮询（不引入 Redis/Kafka）。
- 认领用单条 `UPDATE ... RETURNING` 原子完成：认领 `pending` 或「租约已过期」的 `processing` 任务。
- 租约到期后其它 Worker 可接管（崩溃恢复）。
- 失败进 `retrying` 状态 + 指数退避，超 `max_attempts` 终止。

### 实测验证

- 事件摄入立即返回 `pending`，Worker 异步抽取 → 落库 → `processed`。
- 租约过期后第二个 Worker 可重新认领（单元测试 `TestWorkerLeaseRecovery`）。

---

## 19. 当前决策状态总表

| ADR | 决策主题 | 状态 |
|---|---|---|
| ADR-001 | Cognitive Engine 定位 | Accepted |
| ADR-002 | Hippora 命名 | Proposed |
| ADR-003 | 模块化单体 | Accepted |
| ADR-004 | Cognitive Core 解耦 | Accepted |
| ADR-005 | 单机版使用 SQLite | Accepted |
| ADR-006 | SQLite 是单机版唯一内置数据库 | Accepted |
| ADR-007 | 单用户记忆空间支持多 Agent 共享 | Accepted |
| ADR-008 | Storage Abstraction | Accepted |
| ADR-009 | 双轴记忆分类 | Accepted |
| ADR-010 | Rules-first + LLM Pipeline | Accepted |
| ADR-011 | 在线与后台隔离 | Accepted |
| ADR-012 | API / MCP / SDK 共享业务逻辑 | Accepted |
| ADR-013 | 原始对话默认不复制 | Accepted |
| ADR-014 | Evaluation-driven Development | Accepted |
| ADR-015 | Agent-agnostic | Accepted |
| ADR-016 | 本地任务表 + Worker | Accepted |
| ADR-017 | Hybrid Retrieval | Accepted |
| ADR-018 | FTS5 trigram + bigram 回退 | Accepted |
| ADR-019 | 本地词法向量基线 | Accepted |
| ADR-020 | DB 任务表 + 租约认领 | Accepted |

## 20. ADR 更新规则

以下情况必须更新 ADR：

- 数据库选型发生变化。
- 核心领域模型发生变化。
- 引入新的基础设施。
- 更改 Personal / Project / Agent-private Scope 语义。
- 更改记忆分类体系。
- 更改安全和权限模型。
- 更改 Agent 接入方式。
- 重大性能优化改变架构边界。

ADR 一旦被新决策替代，应保留历史记录，不直接删除。