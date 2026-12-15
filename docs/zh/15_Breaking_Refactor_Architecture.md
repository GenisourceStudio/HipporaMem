# HipporaMem — Breaking Refactor 总体架构

**状态：** 已确认的重构架构基线  
**重构类型：** Breaking Refactor（不承诺旧内部接口或旧 Schema 兼容）  
**适用范围：** 单机开源版  
**决策基线：** Unified Event = normalized；Domain Module = policy；Extensions = independent

> 本文定义重构后的目标架构。重构期间，本文与配套执行计划优先于旧版架构文档中的冲突设计。旧文档暂不删除，待对应实现完成后再统一更新。

## 1. 目标与非目标

HipporaMem 是通用 Agent Cognitive Memory Engine，为同一台个人电脑上的多个 Agent 提供共享、可检索、可演化的长期记忆底座。

目标：
- 通过只读 Agent Adapter 接入不同 Agent 的 Session 数据。
- 将不同来源规范化为统一 Session Event，在内存中交给记忆处理流水线。
- 通过通用 Core 完成记忆生命周期、关系管理、检索和操作审计。
- 通过 Domain Policy 表达项目开发、情感陪伴等场景差异。
- 通过独立 Extensions 按需提供 Evidence、Versioning、Notes/Wiki、Dreaming 等能力。
- 通过 Storage Port 隔离数据库实现；首期 SQLite + WAL。

非目标：
- 不保存完整 Agent Raw Session 或完整 Unified Event。
- 不接管、修改或搬迁 Agent 原始会话文件。
- 不在 Core 中内置具体业务领域语义。
- 首期不实现动态插件加载、微服务、SaaS、多租户或数据库迁移。
- 不为旧内部接口和旧数据库 Schema 提供兼容层。

## 2. 已确认架构决策

| 决策 | 方案 | 强制约束 |
|---|---|---|
| Unified Event | normalized | 标准化事件仅在内存中流转；不建立完整 Event Store |
| Domain Module | policy | 领域差异通过静态注册的策略接口表达，不做动态插件系统 |
| Extensions | independent | 扩展独立模块、独立 Schema/Migration 和生命周期；Core 不依赖扩展 |

补充边界：
- Memory Operation 是 HipporaMem 自身的持久化操作记录，不是 Session Event。
- Source Locator / Checkpoint 是来源定位和增量读取元数据，不是 Raw Session 副本。
- Agent Adapter 与 Storage Adapter 是两个不同方向的适配层。

## 3. 总体架构

```text
Agent Applications
       |
       v
Agent Adapter Layer
 Discovery / Reader / Parser / Normalizer
       |                 Checkpoint
       v
Unified Session Event (in-memory only)
       |
       v
Memory Orchestrator
       |
       +------ Domain Policy Registry
       |       Project / Companion / Other
       |
       +------ Model / Embedding Providers
       |
       v
HipporaMem Core
 Memory Lifecycle / Graph / Retrieval / Operations
       |
       +------ Core Storage Port
       |       SQLite Adapter (WAL)
       |
       +------ Extension Contracts
               Evidence / Versioning / Notes-Wiki / Dreaming
```

## 4. 模块职责

### 4.1 Agent Adapter Layer

每个 Adapter 负责一种 Agent 数据源格式，向 Runtime 提供统一的 Session Event。

职责：
- Discovery：发现 Session 和数据源。
- Reader：只读读取原始记录。
- Parser：解析 Agent 专属格式。
- Normalizer：映射为统一事件。
- Checkpoint：保存游标、来源指纹和处理进度。
- Runtime：协调增量读取、重试、重放和幂等处理。

约束：
- 不写入或修改 Agent 原始文件。
- 不直接调用 Storage Adapter 或 SQL。
- 不在 Adapter 内实现领域记忆提取规则。
- 不要求所有 Agent 都提供相同的原生事件粒度；Adapter 负责映射差异。
- 来源定位信息应尽可能稳定；若源格式没有稳定事件 ID，应基于来源身份与记录内容/游标生成稳定标识。

建议契约（具体签名在 Stage 3 冻结）：

```go
type AgentAdapter interface {
    Name() string
    Discover(ctx context.Context) ([]SessionRef, error)
    Read(ctx context.Context, ref SessionRef, cursor Cursor) (ReadBatch, error)
    Normalize(ctx context.Context, ref SessionRef, record RawRecord) ([]SessionEvent, error)
}
```

CheckpointStore 由 Agent Runtime 通过独立接口管理；Adapter 不负责数据库持久化。

### 4.1.1 首个 Adapter：Pi Agent

首个格式适配器位于 `internal/agent/adapters/pi`，读取 Pi Agent 的 JSONL Session 文件。其当前实现边界：
- Discovery 扫描配置目录（默认 `~/.pi/agent/sessions`）下的 JSONL 会话文件。
- Reader 只读逐行增量读取，以字节 Offset + 已读前缀 SHA-256 构成 Cursor；未写完的尾行不会提前消费。
- Source Fingerprint 和 Cursor 前缀校验用于检测会话文件替换、截断或已读内容被改写。
- Normalizer 首期输出文本消息、工具结果、Compaction、Branch Summary 和 Custom Message。
- 默认不提取 Thinking 块、图片 Base64 和 Tool Call 参数；它们不会进入默认 Memory 输入正文。
- 原始行 Payload 只在当前同步批次内存中存在，不写入 Checkpoint 或 Core DB。

Pi Adapter 已接入 `internal/bootstrap` 的本地 Composition Root，并有合成 JSONL Fixture、Runtime/Policy/Extractor/Core/SQLite/FTS 合成 E2E 与 HTTP Stub 测试。用户本机真实 Pi 目录只读审计也已完成。**但真实 LLM Gateway 抽取、真实 Core 写入、Ollama Vector 初始化和真实 Retrieval 尚未完成端到端验收**；因此应区分“合成 E2E 已实现”与“真实生产链路待验收”。其它 Agent 仍需独立 Adapter、格式 Fixture 和契约测试。

### 4.2 Unified Session Event

SessionEvent 是跨 Agent 的短生命周期输入契约，不是持久化领域实体。

建议字段：
- event_id：Adapter 生成或映射的稳定事件标识。
- agent_id、session_id：来源 Agent 和会话。
- event_type：message、tool_call、tool_result、approval、session_boundary 等标准类型。
- actor/role：user、assistant、tool、system 等。
- content：本次处理所需的文本或结构化内容。
- occurred_at：源事件时间。
- source_locator：原始来源定位信息。
- metadata：非核心的 Agent 特定元数据。

约束：
- 标准化事件只在内存中流转，处理完成后释放。
- 不将完整 content 写入 Event 表或 Checkpoint 表。
- 如记忆需要追溯来源，Core 只保存轻量 source_ref / locator；更完整证据由 Evidence Extension 按需管理。
- 日志不得默认输出完整私密会话内容。

### 4.3 Core

Core 提供与领域无关的通用记忆能力：
- Memory Model：记忆节点和作用域。
- Memory Lifecycle：创建、更新、合并、软删除、衰减。
- Memory Graph：记忆节点之间的关系。
- Retrieval Engine：多路召回、融合、图扩展、重排和上下文组装。
- Memory Operations：幂等操作记录和审计。
- Orchestrator：协调事件处理、策略调用、Provider 和 Storage。

Core 不应识别 Cursor、Claude Code 等 Agent 产品，也不应判断当前属于 Project Development 或 Emotional Companion。

### 4.4 Domain Policy

Domain Policy 只定义“某个领域如何使用通用记忆能力”，不实现第二套 Memory Engine。Core 不依赖任何具体 Domain Policy 实现。

统一契约位于 `internal/domainpolicy/contract`，职责包括：
- `Name()`：返回稳定的策略名称。
- `ShouldProcess(EventContext)`：决定该领域是否处理此类事件。
- `ResolveScope(EventContext)`：根据会话上下文解析 Core Scope。
- `ExtractionGuidance()`：提供领域记忆抽取指导。
- `ValidateCandidate(MemoryCandidate)`：校验候选记忆类型与通用约束。

Model 调用由 Core 的 `MemoryExtractor` Port 与 Provider Adapter 负责；Domain Policy 不直接持有数据库连接、不解析 Agent 文件、不实现检索引擎。

首批最小内置策略：

| Policy | Memory Types（初始集合） | Scope / 输入边界 |
|---|---|---|
| Project Development | project_fact、decision、constraint、task、progress、bug、lesson_learned | Project Scope；可通过 Adapter 提供的通用 `workspace_path` 元数据映射 Project ID |
| Emotional Companion | user_preference、personal_context、relationship_context、important_event、experience、goal | Personal Scope；首期只处理用户直接消息，避免把 Assistant 输出或工具结果当作用户事实 |

两个策略通过 `internal/domainpolicy/registry` 静态注册。Registry 只接受启动时显式注册的策略，不扫描目录、不使用动态 Go plugin，也不改变 Core Schema。

两者必须共用同一 Core Domain、Memory Service、Storage Repository 和 Retrieval Engine；差异仅通过 Policy 指令、事件筛选、Scope 解析和候选校验体现。

### 4.4.1 Agent Event Processing

`internal/agent/application` 是 Agent Contract 与 Core Application 之间的集成层：
1. 接收内存中的 Unified Session Event。
2. 通过静态 Domain Policy Router 选择已注册策略。
3. 解析 Scope 并调用 MemoryExtractor。
4. 校验候选后调用 Core Memory Service。
5. 使用 Event 身份与规范化候选指纹构造幂等键，避免候选排序或新增候选改变原有候选的幂等身份。

静态 Router 支持 AgentID、SessionID、Workspace Path 条件，按匹配条件数量选择最具体规则；不同 Policy 同等匹配时明确报歧义，未匹配时 fail closed，不使用隐式默认策略。多个规则若最终指向同一个 Policy，则允许重叠。

Agent Event Processor 不把 Unified Event 写入 Event Store。Memory 与 Operation Ledger 由 Core 的事务及幂等机制负责。

### 4.4.2 Local Composition Root

`internal/bootstrap` 是单机应用的 Composition Root，负责把 Core SQLite、Agent Checkpoint Store、Pi Adapter、Memory Extractor、静态 Policy Registry/Router 和 Agent Runtime 组装为可启动/关闭的本地 Orchestrator。

Composition Root 依赖具体 Adapter 是预期的依赖方向；Core Domain 和 Core Application 不依赖 Bootstrap 或具体 Adapter。HTTP/MCP Runtime Cutover 仍在后续阶段。

### 4.5 Independent Extensions

Extension 是可选能力包，不属于 Core 必需路径。

首批候选：
- Evidence：多来源证据、来源可信度和引用关系。
- Versioning：记忆内容历史版本与差异。
- Notes/Wiki：Markdown 知识表达、页面组织和链接。
- Dreaming：后台记忆整理、合并、抽象和强化。

每个扩展必须：
- 拥有独立 package、Schema 和版本化 Migration。
- 通过明确的 Extension Contract 注册。
- 声明所需 Core API / Capability。
- 有 Initialize / Start / Stop 生命周期。
- 可独立启用或禁用。
- 禁用后 Core 仍可正常启动和运行。
- 不直接修改 Core 所有的表；通过稳定 ID 和公开 API 关联 Memory。

首期只建设 Extension Contract / Registry 的最小框架，不实现所有扩展功能。动态 Go plugin 加载不在范围内。

## 5. Core 领域模型与最小 Schema

### 5.1 Core-owned 数据

| 表 | 职责 | 备注 |
|---|---|---|
| memories | 规范记忆节点 | Core 的事实权威记录 |
| memory_relations | 记忆图边 | 仅连接 Memory 节点 |
| memory_operations | 记忆操作日志 | 不保存完整 Session Event |
| memory_fts | FTS5 派生索引 | 可从 memories 重建 |

建议 memories 字段：
- id、content、memory_type
- scope_type / scope_id（或等价明确的 Scope 结构）
- importance、confidence、status
- tags_json、entities_json、metadata_json
- source_ref（可空、轻量定位）
- access_count、last_accessed_at
- created_at、updated_at、deleted_at

设计说明：
- Domain 可注册 memory_type，但 Core 只把它当作类型标识，不硬编码具体业务含义。
- Scope 是访问边界，Domain 是语义策略，两者不可混淆。
- entities 首期可用 JSON 元数据，不强制建设独立 Entity 子系统。
- embedding 是可重建派生数据；首期可沿用已有实现并通过 Provider/Index Port 隔离，不能让 Core 依赖具体向量库。
- 置信度和重要度必须分开。

建议 memory_relations 字段：
- id、source_memory_id、target_memory_id
- relation_type、weight、metadata_json、created_at

建议 memory_operations 字段：
- id、operation_type、target_memory_id、result_object_id
- idempotency_key、fingerprint、status、summary、created_at

fingerprint 是规范化操作请求的哈希，用于检测同一个幂等键是否被不同请求复用。Operation 只保存结果对象引用与简短摘要，不保存完整原始对话或原始请求正文。

### 5.2 Agent Integration-owned 数据

`adapter_checkpoints` 由 Agent Integration 模块拥有，可与 Core 共用同一个 SQLite 文件，但不得视为 Core Memory Schema。Agent Integration 使用独立的 `adapter_schema_migrations` 维护自己的 Migration 版本。

建议字段：
- adapter_name、agent_id、session_id
- cursor_value、source_fingerprint
- last_event_key、updated_at

Checkpoint 只保存增量读取和恢复所需的元数据，禁止保存 RawRecord Payload、SessionEvent 正文或完整 Session。Core Schema Migration 不负责创建或升级 Agent Integration 的表。

### 5.3 Extension-owned Schema

| Extension | 独立 Schema 示例 |
|---|---|
| Evidence | memory_evidence、evidence_links |
| Versioning | memory_versions |
| Notes/Wiki | notes、wiki_pages、wiki_links |
| Dreaming | dreaming_runs、dreaming_candidates |

同一 SQLite 文件不代表共享表所有权。每个 Extension 管理自己的 Migration 命名空间和版本。

## 6. 一致性、幂等与事务边界

Unified Event 不落库后，不能依赖 Event Store 做恢复。必须建立以下处理协议：

1. Adapter 读取一个批次，产生稳定 event key 和 source locator。
2. Runtime 将标准化事件交给 Orchestrator。
3. Orchestrator 调用 Domain Policy 和 Model Provider 产生候选。
4. Core 在单个事务中完成 Memory/Relation/Operation 及必要索引写入。
5. 只有在 Core 返回可确认的处理结果后，Runtime 才推进对应 Checkpoint。
6. 若 Memory 事务成功但 Checkpoint 更新失败，重放事件必须由稳定 idempotency key / source key 去重。
7. 若处理失败，Checkpoint 保持在可重试位置；重试不得重复创建记忆。

Memory 写入和 Checkpoint 更新可能位于不同事务边界，因此不能宣称二者天然原子。幂等键必须贯穿候选处理和持久化操作。

## 7. Retrieval Engine

Core 提供统一检索流水线：

1. Query normalization / intent hints。
2. Scope filtering（必须在最终结果阶段再次执行）。
3. Candidate retrieval：FTS5、可选 Vector、Entity/Tag、Recency。
4. Fusion：RRF。
5. Graph expansion：限制深度、扇出和候选数量。
6. Reranking：相关性、重要度、置信度、时效性和访问信号。
7. Context assembly：按 Token Budget 组织结果。

每个 Recall Route 返回按相关度降序排列的 Memory 候选；Core 忽略不同 Route 不可比较的原始分数，按名次执行 RRF。融合前再次过滤 Scope、deleted-state 和 Archived 可见性。Graph Expansion 在多路融合后执行，并受深度、扇出和总候选数量约束。

当前已实现：
- FTS5 是默认关键词召回 Route；Vector 是可选 Route，通过 RRF 与 FTS5 融合。
- Core 只定义 Vector / VectorEmbedder / VectorIndex Ports，不依赖具体模型和数据库实现。
- 可选 SQLite Vector Index 使用独立的 `vector_index_schema_migrations` 与 `memory_vectors`，与 Core 共用 SQLite 文件但 Schema 生命周期独立。
- LexVec 通过本地词法向量实现无服务依赖的基线；Ollama Adapter 在启用前解析 Model Manifest Digest，按模型身份隔离 Vector Namespace。
- Vector 写入在 Core Memory/Operation 事务提交后进行；失败不会回滚规范 Memory，幂等重试可补齐派生索引。
- Vector Index 写入验证 Memory `UpdatedAt`，查询时 Join 回 Core Memory 并再次执行 Scope / lifecycle / revision 检查，防止过时向量覆盖或泄漏。
- `RebuildVectorIndex` 使用 ID 游标回填 active/archived Memory；版本匹配的向量跳过，旧快照无法覆盖新版本。

当前已有 FTS5 默认 Route、可选 Vector Route、Entity/Tag/Recency Metadata Routes、RRF、有限 Graph Expansion、可选 Reranker Port、Source-aware Memory Merge 与 Relation Type Policy。HNSW 已有纯 Go 原型及 Exact 对照评测工具，但尚未获准切换默认路径。Stage 6.3.32/6.3.33 已提供真实 Ollama/HNSW 评测与本地 Bootstrap 工具；**这不等于用户真实 Gateway/Ollama 联调或真实数据质量评测已通过**。仍待完成的重点是具体 Reranker Provider、真实向量检索评测、HNSW 准入与大规模性能报告；独立向量数据库不是首期前置条件。

## 8. Storage Port

Core Application 依赖 Storage Port；SQLite Adapter 实现该 Port。

最低接口边界：
- MemoryRepository
- RelationRepository
- OperationRepository
- UnitOfWork / TransactionManager
- MigrationRunner

SQLite 运行要求：
- WAL 模式、Foreign Keys、Busy Timeout。
- 明确的写事务策略；SQLite 仍是单写者模型，不因 WAL 变成多写者数据库。
- FTS5 与规范 Memory 写入保持一致，或明确采用可重建的事务后索引机制。
- Migration 有版本、顺序和失败回滚策略。
- 数据库特有 SQL、错误码和类型不得泄露到 Core Domain。

ModelProvider、EmbeddingProvider 和可选 VectorIndex 也通过 Ports 注入，但它们不是 Storage Adapter 的一部分。

## 9. 模块依赖规则

| 模块 | 可依赖 | 禁止依赖 |
|---|---|---|
| Core Domain | 标准库、领域类型 | SQLite、Agent Adapter、Domain 实现、Extension 实现 |
| Core Application | Core Domain、Ports | 具体数据库驱动、Agent 文件格式 |
| Agent Adapter | Adapter Contract、Unified Event | Core SQL、领域策略细节 |
| Domain Policy | Policy Contract、通用模型 | SQLite、Agent Parser、Extension 私有实现 |
| Extension | Extension Contract、Core Public API | Core 私有实现、其他 Extension 私有表 |
| Storage Adapter | Storage Port、数据库驱动 | Agent Adapter、Domain Policy |

## 10. 代码组织建议

```text
internal/
  core/
    domain/
    application/
    ports/
    retrieval/
  agent/
    contract/
    runtime/
    checkpoint/
    adapters/
  domainpolicy/
    contract/
    registry/
    builtin/
      project/
      companion/
  extensions/
    contract/
    registry/
    evidence/
    versioning/
    notes/
    dreaming/
  storage/
    sqlite/
      migrations/
  providers/
    model/
    embedding/
  interfaces/
    http/
    mcp/
```

该目录是目标边界，不要求在一个提交中创建全部空目录。按阶段引入实际使用的 package。

## 11. 旧模块处置原则

| 现有模块/能力 | 目标处理 |
|---|---|
| Memory | 重建为 Core Memory Model |
| Entity | 首期降为 Memory Metadata；若审计证明需要独立实体索引，再单独决策 |
| Relation | 重建为 Memory Graph |
| MemoryVersion | 移入 Versioning Extension |
| Source | Core 保留轻量 Source Locator；完整证据移入 Evidence Extension |
| Event | 拆为内存 Unified Session Event 与持久化 Memory Operation |
| Job / Worker | 按 Core Operation、Agent Runtime、Extension Job 重新划分 |
| Retrieval | 重建为通用 Retrieval Engine |
| SQLite | 重建为 Storage Port 的 Adapter |
| HTTP / MCP | 重新绑定统一 Application API |
| Embedding / Vector | Provider / Index Port；保留可验证的实现，避免 Core 耦合 |

处置必须以 Stage 0 代码审计为依据；不能仅按旧文件名删除实现。允许复用算法和测试，但不要求保留旧内部接口或 Schema。

## 12. 安全与隐私约束

- Raw Session 只读，不复制、不修改。
- Unified Event 默认不持久化。
- 日志默认不包含完整消息正文、工具参数或敏感数据。
- Source Locator 可能包含本地路径；Pi 默认向 Core 写入不透明 Agent URI，不持久化真实文件路径。其它 Adapter 也必须对路径和本机标识进行脱敏。
- Scope 过滤必须应用于所有检索通道和图扩展结果。
- 用户纠正、删除和过期信息必须能阻止旧值再次注入。
- 情感陪伴策略不得将一次性情绪表达直接固化为长期人格事实；应保留置信度、时间性和纠正能力。

## 13. 架构验收不变量

1. 无 Agent Adapter 时，Core 仍可通过 API 创建和检索 Memory。
2. 多个 Agent Adapter 可向同一 Core 输入事件。
3. Raw Session 不被写入 HipporaMem 数据库。
4. Unified Session Event 不形成持久化 Event Store。
5. Memory 与 Relation 写入具有明确事务边界。
6. 事件重放不会重复创建 Memory。
7. 两个 Domain Policy 共用同一 Core 和 Storage。
8. 禁用所有 Extensions 后 Core 可独立运行。
9. Core Domain 不依赖 SQLite 或具体 Provider。
10. 所有检索路径都执行 Scope 和 deleted-state 过滤。

## 14. 明确暂缓

- Notes/Wiki 的完整知识编辑器。
- 完整 Evidence / Versioning / Dreaming 功能。
- 动态插件加载。
- 独立微服务和分布式队列。
- PostgreSQL Adapter 实现。
- 自动化跨 Agent 文件写入或 Session 接管。

这些能力不得阻塞 Core 重构。
## 12. Structured Memory 与 Notes/Wiki

两者是互补的知识表达，不应合并成同一种记录：
- Structured Memory 是原子化、可寻址、可更新、可建立关系的知识单元，适合用户偏好、项目事实、约束、决策、任务进展和经验。
- Notes/Wiki 是组织化 Markdown 文档，适合项目概览、架构说明、决策记录、技术专题和跨记忆总结。
- 两者通过稳定 ID 和显式引用关联。Note 可以引用 Memory，Memory 可以关联 Note；禁止把整篇 Note 盲目拆成大量重复 Memory。
- Notes/Wiki 作为独立 Extension 管理正文、链接、版本和自己的 Schema/Migration。Core 不拥有 Note 表，也不依赖该 Extension 才能启动。
- 两者通过统一 Retrieval Port 暴露带类型、来源、Scope、更新时间和定位信息的结果；Context Assembly 根据任务选择原子 Memory、文档片段或两者组合。
- 文档切片、FTS/Vector 索引是可重建派生数据；规范正文由 Notes/Wiki Extension 管理。
- 首期不要求 Wiki UI。先冻结 Extension Contract、稳定引用和统一检索结果契约。

## 13. 目标检索与上下文流水线

Query + Agent Identity + Visible Scopes → Query Understanding → FTS / Vector / Metadata / Graph Routes → RRF Fusion → Bounded Graph Expansion → Optional Reranker → Scope/Lifecycle Revalidation → Memory + Notes/Wiki Candidates → Context Assembly（去重、Token Budget、来源）→ Context Bundle。

Scope 与 lifecycle 是安全边界，必须在召回、扩展和最终组装阶段持续校验。Reranker 只能重排已授权候选，不能新增候选或扩大可见范围。FTS 和 Vector 是派生索引，规范数据以各自 Owner 的存储为准。

## 14. 运行时与可靠性边界

- 首期采用 Go Modular Monolith 和本地 Worker；微服务和外部消息队列不是前置条件。
- SQLite + WAL 是首期默认存储。Core、Agent Checkpoint、Vector Index 和 Extension 可共用文件，但各自拥有独立表和 Migration 命名空间。
- Storage Port 表达领域能力，避免 SQLite SQL 类型泄漏到 Domain。未来数据库 Adapter 不代表首期承诺数据库迁移。
- 规范数据提交与派生索引更新分离；派生索引失败可重试或重建，不回滚已提交的规范 Memory。
- 备份/恢复需覆盖 Core、Checkpoint 和启用的 Extension 数据，并明确 WAL 一致性、恢复顺序和版本策略。
- 删除需传播到 FTS、Vector、缓存及派生内容；Extension 引用也必须定义失效语义。
- Raw Agent Session 不进入 Core；仅 Policy 选中的事件正文可按配置发送给 LLM Provider。日志默认不得记录会话正文、Token 或敏感凭据。

## 15. 待 ADR 冻结的架构事项

Memory Versioning 与 Evidence 所有权；Notes/Wiki 正文、引用、索引和删除语义；Vector Namespace 与 Embedding 升级；HNSW 准入、持久化和崩溃恢复；Worker 重试、租约和关机；多 Agent 身份与 Scope 授权；SQLite 备份、恢复和 Migration 失败恢复。

任务状态以配套的 Master Implementation Backlog 为准；近期执行顺序以 Breaking Refactor Execution Plan 为准。
