# Hippora — 技术路线图与 Stage 0 实施计划

**文档版本：** v1.0  
**文档状态：** 实施规划草案  
**开发方式：** Vibe Coding  
**主要开发环境：** macOS  
**核心目标：** 先验证关键技术，再进入正式产品开发

---

## 1. 文档目标

本文定义 Hippora 的阶段性产品路线、技术实施顺序、Stage 0 技术验证任务、验收条件和 AI Coding Agent 执行规范。

Hippora 不应一开始就建设完整 Cognitive Engine。

正确的实施策略是：

1. 验证最关键的技术假设。
2. 确定领域模型和模块边界。
3. 建立最小可运行系统。
4. 通过评测验证记忆质量。
5. 再逐步增加高级认知能力。

## 2. 总体产品路线图

< table />

| 阶段 | 名称 | 核心目标 |
|---|---|---|
| Stage 0 | Technical Validation | 验证技术路线和关键架构 |
| Stage 1 | Memory Foundation | 建立可靠的基础记忆能力 |
| Stage 2 | Memory Intelligence | 增加冲突、更新和生命周期智能 |
| Stage 3 | Knowledge Consolidation | 跨会话知识整合和经验抽象 |
| Stage 4 | Cognitive Intelligence | 动态检索和高级认知能力 |
| Stage 5 | Personal Cognitive Experience | 完善个人本地记忆管理与多 Agent 接入体验 |

## 3. Stage 0 — Technical Validation

### 3.1 目标

Stage 0 不是正式产品开发阶段，而是技术验证阶段。

需要回答：

- Desktop 是否适合采用当前选定的运行架构？
- SQLite 能否满足初期存储需求？
- Storage Abstraction 应该如何设计？
- FTS 与向量检索如何组合？
- LLM Pipeline 的质量、延迟和成本如何？
- 如何实现后台任务和在线检索隔离？
- API 与 MCP 如何共享核心逻辑？
- 如何让同一 Hippora 实例中的多个 Agent 共享 Personal 记忆并遵守 Project / Agent-private 边界？

### 3.2 Stage 0 输出物

必须产出：

1. 技术选型验证报告。
2. SQLite Schema PoC。
3. Storage Port 最小接口。
4. FTS / Vector / Hybrid Retrieval 对比报告。
5. LLM Extraction / Deduplication 对比报告。
6. Background Worker PoC。
7. API / MCP PoC。
8. 共享领域模型原型。
9. 可重复运行的评测数据集。
10. ADR 决策记录。

### 3.3 Stage 0 技术验证任务

#### Task 0.1 — 开发环境与工程骨架

目标：

建立 Hippora 的最小工程骨架。

验证：

- Mac 开发环境。
- 后端服务启动。
- 数据库连接。
- 配置加载。
- 结构化日志。
- 基础自动化测试。

验收：

- 本地可以一条命令启动服务。
- 可以运行测试。
- 可以连接 SQLite。
- 配置文件和密钥管理边界清晰。
- 工程目录体现模块边界。

#### Task 0.2 — Unified Memory Model

目标：

建立统一领域模型。

验证对象：

- Memory
- Memory Version
- Source
- Event
- Entity
- Relation
- Conflict
- Job

重点：

- Cognitive Type 与 Content Category 分离。
- Scope 模型明确。
- 时间字段语义明确。
- Lifecycle 状态机明确。
- Provenance 可追溯。

验收：

- 核心领域对象有明确结构。
- 领域模型不依赖数据库类型。
- 关键对象有单元测试。
- Schema 与领域对象之间有清晰映射。

#### Task 0.3 — SQLite Storage Adapter

目标：

验证 SQLite 作为 Desktop 初始数据库的可行性。

验证：

- 事务。
- Migration。
- 并发读写。
- 索引。
- 数据备份。
- 数据恢复。
- 数据库文件增长。

验收：

- Memory CRUD 正常。
- Memory Version 事务一致。
- Source 关联正常。
- 数据迁移可重复验证。
- 删除状态可以可靠传播。

#### Task 0.4 — Storage Abstraction

目标：

确定最小 Storage Port。

重点验证：

- Repository Interface。
- Transaction Manager。
- Migration Interface。
- Pagination。
- Filtering。
- Batch Operations。

验收：

- Cognitive Core 不直接引用 SQLite 客户端。
- Repository 接口以领域操作为中心。
- SQLite Adapter 是独立实现。
- 可以通过测试替身验证领域逻辑。

不要求 Stage 0 同时实现第二种数据库。

#### Task 0.5 — Embedding 与检索验证

目标：

比较不同检索方式。

测试方案：

1. Exact Lookup。
2. Keyword / FTS。
3. Vector Retrieval。
4. Hybrid Retrieval。

评测维度：

- Precision@K。
- Recall@K。
- MRR。
- nDCG。
- P50/P95 Latency。
- 索引构建时间。
- 存储占用。
- 更新和删除成本。

验收：

- 有固定测试集。
- 可以重复运行。
- 可以比较不同 Embedding Model。
- 确定首版检索基线。
- 中文检索表现经过实际验证。

#### Task 0.6 — LLM Formation Pipeline

目标：

验证从事件到记忆的基本形成流程。

```text
Event
  |
  v
Rules Filtering
  |
  v
LLM Structured Extraction
  |
  v
Validation
  |
  v
Candidate Memory
  |
  v
Duplicate Detection
  |
  v
Persistence
```

需要比较：

- 不同模型的提取质量。
- 规则过滤与 LLM 直接提取。
- 单阶段与分阶段处理。
- 不同 Prompt 版本。
- Structured Output 的稳定性。

评测：

- Extraction Precision。
- Extraction Recall。
- Classification Accuracy。
- Duplicate Detection Accuracy。
- Cost per Event。
- P50/P95 Latency。

验收：

- 结构化输出可以通过 Schema 校验。
- 错误输出有明确处理策略。
- 重试不会重复创建记忆。
- 每条候选可以追溯来源。
- LLM 调用有成本和延迟记录。

#### Task 0.7 — Deduplication PoC

目标：

验证新候选与旧记忆之间的关系判断。

关系：

- Duplicate
- Reinforcement
- Refines
- Supersedes
- Contradicts
- Unrelated

建议流程：

1. 规则过滤。
2. 精确哈希比较。
3. 关键词候选召回。
4. 向量候选召回。
5. 对有限候选进行语义判断。
6. 产生处理提案。
7. 按策略执行或等待审核。

验收：

- 能区分重复与补充。
- 不会轻易合并不同时间的事实。
- 不会无条件覆盖旧记忆。
- 低置信度结果进入待审核。
- 可以记录判断依据。

#### Task 0.8 — Background Worker

目标：

验证耗时任务异步化。

任务：

- Extraction
- Embedding
- Indexing
- Deduplication

验收：

- 任务具备幂等键。
- 任务失败可以重试。
- 应用重启后可以恢复。
- Worker 不阻塞在线 Retrieval。
- 删除后的任务不会复活记忆。

#### Task 0.9 — API / MCP PoC

目标：

验证 Agent 接入。

实现：

- Health
- Event Ingestion
- Memory Search
- Memory Get
- Context Build

验收：

- HTTP API 正常。
- MCP Tool 可以调用。
- API 与 MCP 返回结果语义一致。
- Scope 校验有效。
- 错误格式统一。

#### Task 0.10 — Local Multi-Agent Memory Sharing

目标：

验证多个本地 Agent 可以安全地共享同一份个人记忆空间。

验收：

- Personal / Global 记忆可以跨 Agent 检索。
- Project 记忆只对当前 Project 上下文可见。
- Agent-private 记忆只对指定 Agent 可见。
- AgentID 作为来源信息保留，不作为默认隔离条件。
- Cognitive Core 通过 Storage Port 与 SQLite 解耦。
- Model Adapter 可以独立替换。

#### Task 0.11 — Evaluation Harness

目标：

建立最小可重复评测系统。

包含：

- 测试数据集。
- Ground Truth。
- 模型配置。
- Prompt 版本。
- 检索配置。
- 指标计算。
- 结果记录。
- 实验对比。

验收：

- 同一配置可以重复运行。
- 可以对比不同模型。
- 可以对比不同检索策略。
- 能输出成本、质量和延迟报告。

## 4. Stage 0 执行顺序

建议分为四个 Sprint。

### Sprint 0A — 基础工程验证

- Task 0.1
- Task 0.2
- Task 0.3
- Task 0.4

输出：最小工程骨架、领域模型、SQLite Adapter、Storage Port。

### Sprint 0B — 检索技术验证

- Task 0.5
- Evaluation Harness 基础部分

输出：检索实验数据和首版方案建议。

### Sprint 0C — 记忆形成验证

- Task 0.6
- Task 0.7
- Task 0.8

输出：Formation Pipeline 和异步任务原型。

### Sprint 0D — Agent 接入验证

- Task 0.9
- Task 0.10
- Task 0.11

输出：API / MCP PoC、跨 Agent Scope 验证、评测报告。

Sprint 是建议的工作组织方式，不代表固定工期。

## 5. Stage 0 技术选型决策清单

| 项目 | 当前方向 | 最终确认方式 |
|---|---|---|
| Desktop 数据库 | SQLite | PoC |
| 桌面容器 | Wails 或同类方案 | 原型对比 |
| Backend | 待工程验证 | 开发效率与维护成本 |
| FTS | SQLite FTS5 候选 | 中文检索测试 |
| Vector | 待验证 | 性能与质量对比 |
| LLM Provider | 用户可配置 | Adapter 验证 |
| Embedding | 用户可配置 | 质量和成本测试 |
| Job Queue | 本地任务表 + Worker | 恢复和幂等测试 |
| Agent Protocol | HTTP + MCP | PoC |

## 6. Stage 1 — Memory Foundation

Stage 1 的目标是形成可用的第一个产品版本。

### 功能范围

- Unified Memory Model。
- Event Ingestion。
- Memory Extraction。
- 基础 Classification。
- 基础 Deduplication。
- SQLite Adapter。
- Keyword Retrieval。
- Vector Retrieval。
- Hybrid Retrieval。
- Context Assembly。
- HTTP API。
- MCP Server。
- Model Adapter。
- Memory Inspector。
- 基础 Evaluation。

### 暂不包含

- 复杂多跳关系推理。
- 高级自适应记忆策略。
- 完整知识图谱。
- 云端托管和多用户组织协作。
- 账号、订阅与计费系统。

## 7. Stage 2 — Memory Intelligence

目标：让记忆不仅能存储和检索，还能正确更新和演化。

主要能力：

- Conflict Detection。
- Conflict Resolution。
- Entity Recognition。
- Relation Management。
- Memory Versioning。
- Reinforcement。
- Decay。
- Expiration。
- Forgetting。
- Update Proposal。

## 8. Stage 3 — Knowledge Consolidation

目标：从大量分散记忆中形成稳定的知识结构。

主要能力：

- Cross-session Consolidation。
- Experience Extraction。
- Project Summary。
- Decision History。
- Knowledge Abstraction。
- Memory Network Optimization。

## 9. Stage 4 — Cognitive Intelligence

目标：提高 Agent 使用记忆的智能程度。

主要能力：

- Multi-hop Retrieval。
- Dynamic Context Assembly。
- Task Relevance Evaluation。
- Adaptive Memory Policy。
- Temporal Reasoning。
- Advanced Cognitive Evaluation。

## 10. Stage 5 — Personal Cognitive Experience

目标：在核心记忆能力稳定后，完善个人用户对本地记忆空间的管理体验。

主要能力：

- 多 Agent 接入管理。
- Personal / Project / Agent-private Scope 检查。
- 更完善的 Memory Inspector。
- 本地备份与恢复体验。
- 记忆纠错与批量维护工具。

该阶段仍保持单机、本地、单用户边界，不引入账号中心、组织、租户或计费系统。

## 11. Vibe Coding 执行规范

Hippora 采用 AI Coding Agent 辅助开发。

推荐流程：

```text
Product / Architecture Document
             |
             v
         Task Definition
             |
             v
      Cursor / AI Agent
             |
             v
        Implementation
             |
             v
         Automated Test
             |
             v
       Human Review
             |
             v
       ADR / Doc Update
```

### 11.1 不允许 AI Agent 自行改变架构基线

AI Coding Agent 不得在没有确认的情况下：

- 更换数据库。
- 更换核心语言。
- 引入微服务。
- 删除 Storage Abstraction。
- 将 Cognitive Core 与 UI 耦合。
- 将模型 Provider 写死。
- 改变 Memory 分类体系。
- 改变 Scope 隔离语义。

发现架构冲突时，先提出方案和 ADR，不直接擅自修改。

### 11.2 每个任务必须包含

- 背景。
- 目标。
- 范围。
- 非目标。
- 输入输出。
- 约束。
- 验收标准。
- 测试要求。
- 文档更新要求。

### 11.3 代码完成不等于任务完成

每个任务必须通过：

- 编译。
- 单元测试。
- 集成测试（适用时）。
- 关键边界测试。
- 文档检查。

## 12. Cursor 执行提示模板

以下提示可以作为每个 Stage 0 任务的基础模板。

```text
你正在参与 Hippora 项目开发。

Hippora 是面向 AI Agent 的 Cognitive Engine。
当前阶段是 Stage 0 — Technical Validation。

在开始修改代码前，请先阅读：
1. Product Strategy
2. PRD
3. Cognitive Architecture
4. Unified Memory Model
5. System Architecture
6. 当前任务对应的技术文档
7. ADR

执行要求：

1. 不得自行改变已经确认的架构决策。
2. 不得让 Cognitive Core 直接依赖数据库或模型 SDK。
3. 使用明确的接口和模块边界。
4. 优先采用最小可验证实现。
5. 不要提前引入微服务或不必要的基础设施。
6. 先分析现有工程，再提出实施计划。
7. 实施前列出将要修改的文件。
8. 实施后运行相关测试。
9. 输出测试结果和未解决问题。
10. 同步更新必要的技术文档。

如果发现文档冲突、技术不可行或架构边界不明确：
停止相关实现，先列出问题和建议方案，不要自行作出重大架构决定。

当前任务：
[在此填写具体任务]

验收标准：
[在此填写验收条件]
```

## 13. Stage 0 完成标准

Stage 0 只有在以下条件满足后才能结束：

- [ ] 工程骨架可运行。
- [ ] 领域模型完成初版验证。
- [ ] SQLite Adapter 可用。
- [ ] Storage Port 边界清晰。
- [ ] FTS 与 Vector 方案完成比较。
- [ ] Hybrid Retrieval 有可重复评测。
- [ ] Extraction Pipeline 有质量数据。
- [ ] Deduplication 有测试数据。
- [ ] Background Worker 具备恢复能力。
- [ ] API / MCP PoC 可用。
- [ ] Personal 记忆跨 Agent 共享，Project 与 Agent-private 边界通过测试。
- [ ] Evaluation Harness 可运行。
- [ ] 关键 ADR 已记录。
- [ ] 重大技术风险已识别并有处理方案。

## 14. 项目管理原则

建议使用三类任务：

### Architecture Task

架构决策和边界定义。

### Engineering Task

实际代码实现和技术验证。

### Evaluation Task

实验数据、性能测试和质量验证。

不能把所有任务都归类为普通开发任务。

## 15. 架构结论

Hippora 应以 Stage 0 验证作为正式产品开发的前置阶段。

开发顺序应为：

**先验证领域模型和存储，再验证检索与记忆形成，最后验证 Agent 接入和共享架构。**

Stage 0 的产出不是一个功能完整的产品，而是一套经过验证、可重复、可以安全进入 Stage 1 的技术基线。