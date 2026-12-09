# Hippora — 记忆存储 Schema 设计

**文档版本：** v1.0  
**文档状态：** 架构设计草案  
**所属模块：** Memory Storage  
**适用版本：** 单机开源版  
**数据库策略：** Storage Port + SQLite Adapter

---

## 1. 文档目标

本文定义 Hippora 的记忆存储架构、核心数据表、数据关系、索引策略和数据一致性要求。

设计目标：

1. 建立统一的记忆持久化模型。
2. 支持记忆的形成、检索、更新、关联和生命周期管理。
3. 支持记忆版本与来源追踪。
4. 支持关键词检索和向量检索。
5. 支持同一台个人电脑上的多个 Agent 共享一份本地记忆空间。
6. 避免 Cognitive Core 与特定数据库绑定。
7. 保证派生索引可以重建，不影响权威记忆数据。

## 2. 存储架构原则

### 2.1 领域模型与物理 Schema 分离

Hippora 的统一领域模型定义业务语义，Storage Adapter 负责将领域对象映射到具体数据库。

```text
Cognitive Core
      |
      v
Domain Repository Interfaces
      |
      v
Storage Port
      |
      v
SQLite Adapter
      |
      v
Local SQLite Database
```

领域层不得直接使用 SQLite 特有的数据类型、SQL 函数或事务实现。

### 2.2 权威数据与派生数据分离

**权威数据（Canonical Data）：**

- Memory
- Memory Version
- Source
- Event
- Entity
- Relation
- Conflict
- Lifecycle State

**派生数据（Derived Data）：**

- Embedding
- Full-text Index
- Search Cache
- Retrieval Cache
- Consolidated Search Metadata

权威数据决定系统中的真实状态。派生数据可以通过权威数据重新生成。

### 2.3 单机版存储边界

- 单机开源版使用 SQLite，作为唯一内置支持的数据库。
- Core 通过 Storage Port 与 SQLite Adapter 解耦。
- 不为当前产品范围之外的云端数据库预建适配器。
- 所有核心数据保存在本地个人记忆空间中。

## 3. 数据库逻辑分层

建议将数据划分为六个逻辑域：

| 数据域 | 主要内容 |
|---|---|
| Memory Domain | 记忆主体、版本、状态 |
| Source Domain | 来源、证据、溯源 |
| Knowledge Domain | 实体、关系 |
| Processing Domain | 事件、任务、冲突 |
| Retrieval Domain | 向量、全文索引、检索记录 |
| Evaluation Domain | 评测数据和运行结果 |

这些是逻辑分组，不要求首版拆成独立数据库。

## 4. 核心数据表

### 4.1 memories — 记忆主表

保存权威记忆记录。

| 字段 | 类型建议 | 说明 |
|---|---|---|
| id | TEXT | 主键 |
| scope_type | TEXT | personal / project / agent_private |
| agent_id | TEXT | 来源 Agent 标识 |
| project_id | TEXT | 项目标识 |
| cognitive_type | TEXT | 认知类型 |
| content_category | TEXT | 内容类别 |
| content | TEXT | 记忆正文 |
| normalized_content | TEXT | 规范化正文 |
| confidence | REAL | 置信度 |
| importance | REAL | 重要性 |
| status | TEXT | 生命周期状态 |
| valid_from | TEXT | 事实有效起始时间 |
| valid_until | TEXT | 事实有效结束时间 |
| created_at | TEXT | 创建时间 |
| updated_at | TEXT | 更新时间 |
| last_accessed_at | TEXT | 最近访问时间 |
| access_count | INTEGER | 访问次数 |
| current_version | INTEGER | 当前版本号 |
| metadata_json | TEXT | 扩展元数据 |

设计说明：

- cognitive_type 和 content_category 必须分开存储。
- confidence 和 importance 不能合并。
- valid_from / valid_until 描述事实有效时间。
- created_at / updated_at 描述系统记录时间。
- metadata_json 仅用于扩展属性，不应把核心业务字段全部塞入 JSON。

### 4.2 memory_versions — 记忆版本表

保存记忆内容的历史变化。

| 字段 | 类型建议 | 说明 |
|---|---|---|
| id | TEXT | 主键 |
| memory_id | TEXT | 所属记忆 |
| version_no | INTEGER | 版本号 |
| content | TEXT | 该版本内容 |
| cognitive_type | TEXT | 认知类型 |
| content_category | TEXT | 内容类别 |
| confidence | REAL | 置信度 |
| importance | REAL | 重要性 |
| status | TEXT | 版本对应状态 |
| change_type | TEXT | 变更类型 |
| change_reason | TEXT | 变更原因 |
| source_id | TEXT | 变更来源 |
| created_at | TEXT | 创建时间 |
| created_by | TEXT | 操作者 |

建议对 memory_id + version_no 建立唯一约束。

### 4.3 sources — 来源表

记录记忆的来源和证据位置。

| 字段 | 类型建议 | 说明 |
|---|---|---|
| id | TEXT | 主键 |
| source_type | TEXT | 来源类型 |
| source_ref | TEXT | 来源引用 |
| source_event_id | TEXT | 关联事件 |
| actor | TEXT | 来源主体 |
| event_at | TEXT | 来源事件时间 |
| evidence_pointer | TEXT | 证据位置 |
| trust_level | REAL | 来源可信度 |
| raw_content_retained | INTEGER | 是否保留原始内容 |
| metadata_json | TEXT | 扩展元数据 |
| created_at | TEXT | 创建时间 |

默认不复制全部原始对话。

source_ref 可以指向 Agent 原始数据目录中的会话或消息，但必须考虑来源数据被移动、删除或权限发生变化的情况。

### 4.4 memory_sources — 记忆与来源关联表

一条记忆可以由多个来源支持。

| 字段 | 类型建议 | 说明 |
|---|---|---|
| memory_id | TEXT | 记忆 ID |
| source_id | TEXT | 来源 ID |
| evidence_role | TEXT | 证据角色 |
| created_at | TEXT | 关联时间 |

evidence_role 示例：

- primary
- supporting
- contradicting
- derived_from

### 4.5 events — 事件表

记录接收到的 Agent 事件。

| 字段 | 类型建议 | 说明 |
|---|---|---|
| id | TEXT | 主键 |
| scope_type | TEXT | personal / project / agent_private |
| agent_id | TEXT | 来源 Agent |
| project_id | TEXT | 项目 |
| event_type | TEXT | 事件类型 |
| source_ref | TEXT | 来源引用 |
| idempotency_key | TEXT | 幂等键 |
| payload_hash | TEXT | 内容哈希 |
| occurred_at | TEXT | 事件发生时间 |
| received_at | TEXT | 接收时间 |
| processing_status | TEXT | 处理状态 |
| metadata_json | TEXT | 扩展元数据 |

如果系统不保留原始事件正文，payload_hash 和 source_ref 仍然可以支持重复检测和来源追踪。

### 4.6 entities — 实体表

保存知识中的实体。

| 字段 | 类型建议 | 说明 |
|---|---|---|
| id | TEXT | 主键 |
| entity_type | TEXT | 实体类型 |
| canonical_name | TEXT | 标准名称 |
| normalized_name | TEXT | 规范化名称 |
| aliases_json | TEXT | 别名 |
| description | TEXT | 描述 |
| metadata_json | TEXT | 扩展元数据 |
| created_at | TEXT | 创建时间 |
| updated_at | TEXT | 更新时间 |

### 4.7 relations — 关系表

连接记忆、实体和其他知识对象。

| 字段 | 类型建议 | 说明 |
|---|---|---|
| id | TEXT | 主键 |
| from_object_id | TEXT | 起点对象 ID |
| from_object_type | TEXT | 起点类型 |
| to_object_id | TEXT | 终点对象 ID |
| to_object_type | TEXT | 终点类型 |
| relation_type | TEXT | 关系类型 |
| confidence | REAL | 关系置信度 |
| source_id | TEXT | 关系来源 |
| created_at | TEXT | 创建时间 |
| metadata_json | TEXT | 扩展元数据 |

关系类型包括：

- supports
- contradicts
- supersedes
- refines
- duplicates
- derived_from
- related_to
- mentions

首版不需要建设完整图数据库。关系表足以支持基础关联查询。

### 4.8 memory_entities — 记忆与实体关联表

| 字段 | 类型建议 | 说明 |
|---|---|---|
| memory_id | TEXT | 记忆 ID |
| entity_id | TEXT | 实体 ID |
| role | TEXT | 实体在记忆中的角色 |
| created_at | TEXT | 创建时间 |

### 4.9 conflicts — 冲突表

| 字段 | 类型建议 | 说明 |
|---|---|---|
| id | TEXT | 主键 |
| memory_id | TEXT | 已有记忆 |
| candidate_memory_id | TEXT | 新候选记忆 |
| conflict_type | TEXT | 冲突类型 |
| status | TEXT | 处理状态 |
| analysis | TEXT | 分析结果 |
| resolution | TEXT | 解决方案 |
| resolved_by | TEXT | 处理主体 |
| resolved_at | TEXT | 处理时间 |
| created_at | TEXT | 创建时间 |

### 4.10 jobs — 后台任务表

| 字段 | 类型建议 | 说明 |
|---|---|---|
| id | TEXT | 主键 |
| job_type | TEXT | 任务类型 |
| idempotency_key | TEXT | 幂等键 |
| status | TEXT | 任务状态 |
| payload_json | TEXT | 任务参数 |
| attempt_count | INTEGER | 尝试次数 |
| max_attempts | INTEGER | 最大尝试次数 |
| available_at | TEXT | 可执行时间 |
| locked_at | TEXT | 锁定时间 |
| last_error | TEXT | 最近错误 |
| created_at | TEXT | 创建时间 |
| updated_at | TEXT | 更新时间 |

任务状态建议：

- pending
- processing
- succeeded
- retrying
- failed
- cancelled

### 4.11 memory_vectors — 持久化向量表

当前单机版使用 SQLite 保存向量数据，确保独立 HTTP / MCP 进程访问同一份向量索引。

| 字段 | 实际类型 | 说明 |
|---|---|---|
| memory_id | TEXT | 对应的 Memory ID |
| embedding_model | TEXT | Embedder ID / 模型版本标识 |
| vector_json | BLOB | 由对应 Embedder Codec 序列化的向量 |
| memory_version | INTEGER | 生成该向量时的 Memory.current_version；0 表示版本未知，需要重建 |
| updated_at | TEXT | 最近一次写入时间 |

主键为 (memory_id, embedding_model)。不同 Embedding Model 的向量分别保存，不能混合比较。删除记忆时清理对应的全部模型向量。

当前实现使用 SQLite 持久化向量，并在本地执行精确相似度扫描；没有依赖向量数据库服务或 SQLite 向量扩展。向量数据是派生索引，SQLite 中的规范 Memory 记录仍然是权威数据。

### 4.12 retrieval_traces — 检索追踪表

| 字段 | 类型建议 | 说明 |
|---|---|---|
| id | TEXT | 主键 |
| request_id | TEXT | 请求 ID |
| scope_json | TEXT | 检索范围 |
| query_hash | TEXT | 查询哈希 |
| routes_json | TEXT | 使用的检索路由 |
| candidate_ids_json | TEXT | 候选 ID |
| selected_ids_json | TEXT | 最终选中 ID |
| token_budget | INTEGER | Token 预算 |
| latency_ms | INTEGER | 耗时 |
| created_at | TEXT | 创建时间 |

默认避免持久化未经脱敏的完整用户查询。

### 4.13 evaluation_runs — 评测运行表

| 字段 | 类型建议 | 说明 |
|---|---|---|
| id | TEXT | 主键 |
| suite_name | TEXT | 评测套件 |
| dataset_version | TEXT | 数据集版本 |
| configuration_json | TEXT | 运行配置 |
| metrics_json | TEXT | 指标结果 |
| started_at | TEXT | 开始时间 |
| completed_at | TEXT | 完成时间 |
| status | TEXT | 运行状态 |

## 5. 表之间的关系

```mermaid
erDiagram
    MEMORIES ||--o{ MEMORY_VERSIONS : has
    MEMORIES ||--o{ MEMORY_SOURCES : supported_by
    SOURCES ||--o{ MEMORY_SOURCES : referenced_by
    EVENTS ||--o{ SOURCES : produces
    MEMORIES ||--o{ MEMORY_ENTITIES : mentions
    ENTITIES ||--o{ MEMORY_ENTITIES : appears_in
    MEMORIES ||--o{ RELATIONS : participates
    MEMORIES ||--o{ EMBEDDINGS : indexed_by
    MEMORIES ||--o{ CONFLICTS : involved_in
    JOBS }o--|| MEMORIES : processes
```

说明：该图用于表达逻辑关系。具体外键和多态关联方式需要由数据库适配器设计决定。

## 6. 索引策略

### 6.1 基础索引

建议：

- memories(scope_type, project_id, status)
- memories(scope_type, agent_id, status)
- memories(cognitive_type, content_category)
- memories(valid_from, valid_until)
- memory_versions(memory_id, version_no)
- events(idempotency_key)
- sources(source_ref)
- relations(from_object_id, relation_type)
- relations(to_object_id, relation_type)
- jobs(status, available_at)

唯一约束和索引必须结合实际查询模式验证，避免过度索引。

### 6.2 全文索引

全文检索属于派生索引。

要求：

- 支持增量更新。
- 支持索引重建。
- 删除记忆后立即屏蔽搜索结果。
- 支持语言分词策略。
- 记录索引版本。

SQLite 首版可以评估 FTS5，但中文分词效果需要单独测试。

### 6.3 向量索引

当前单机实现将向量序列化后写入 SQLite 的 memory_vectors 表，并由多个本地进程共享。

检索要求：

- 向量查询和写入使用相同的 Embedding Model ID。
- 先从向量索引获取候选，再从规范 Memory 表加载记录并重新执行 Scope / 生命周期过滤。
- 更新记忆内容时覆盖对应模型的向量，并记录对应的 current_version。
- 启动重建只处理缺失向量或 memory_version 与规范 Memory.current_version 不一致的记录，避免多个本地 Agent 进程重复执行 Embedding。
- 旧版本向量记录的 memory_version 默认是 0，会在升级后的首次重建中刷新。
- 删除记忆时清理所有模型版本的向量。
- 进程启动时可从 SQLite 中检查并补建缺失向量。
- 不同 Embedding Model ID 的向量不混合比较。

当前向量查询采用本地精确扫描，适用于单机初始规模；未来是否需要 ANN 或 SQLite 扩展，应由实测数据决定。

## 7. 事务与一致性

### 7.1 记忆创建事务

一次记忆创建至少需要保证：

1. Memory 写入成功。
2. 初始 Version 写入成功。
3. Source 关联写入成功。
4. 后台任务或 Outbox 事件写入成功。

这些权威记录应在同一个事务边界内完成。

### 7.2 派生索引一致性

Embedding 和全文索引不必与 Memory 写入同步完成。

采用：

```text
Canonical Write
      |
      v
Transaction Commit
      |
      v
Outbox / Job
      |
      v
Background Worker
      |
      +--> Embedding
      |
      +--> Full-text Index
      |
      +--> Search Metadata
```

### 7.3 删除一致性

删除请求成功后：

- 权威记录进入 deleted 状态。
- 所有检索路径立即排除该记录。
- 缓存立即失效或通过删除标记阻断。
- 后台清理派生数据。
- 不允许后续任务重新生成已删除记忆的索引。

## 8. Storage Abstraction

建议定义以下最小接口：

- MemoryRepository
- MemoryVersionRepository
- SourceRepository
- EntityRepository
- RelationRepository
- EventRepository
- JobRepository
- EmbeddingRepository
- TransactionManager
- MigrationManager

不要在首版为所有可能的数据库能力建立复杂抽象。

接口应以 Hippora 实际需要的领域操作为中心，而不是简单复制某个数据库的 API。

## 9. 单机版存储策略

- 内置数据库：SQLite。
- 运行方式：个人电脑上的本地服务。
- 一台电脑上的多个 Agent 连接同一个 Hippora 实例。
- 默认共享个人全局记忆；项目和 Agent-private 记忆通过 scope_type、project_id 和 agent_id 表达范围。
- AgentID 用于来源追踪，不作为默认记忆所有权或隔离条件。
- 向量数据持久化在 SQLite 的 memory_vectors 表，并由多个 HTTP / MCP 进程共享。
- 当前向量检索采用本地精确扫描；Memory 规范记录始终是权威数据，向量索引可以重建。

## 10. Schema 版本管理

- 当前单机版使用版本化 Schema 初始化。
- 未来版本的结构调整应使用可验证的版本化 Migration。
- 早期原型数据库不属于兼容范围，不提供旧库数据迁移；升级到当前单机版前需重新创建本地数据库。
- FTS 与向量索引等派生数据应支持重建。

## 11. Stage 0 待验证事项

1. SQLite 事务与并发写入表现。
2. FTS5 中文检索效果。
3. 本地向量检索方案的性能和维护成本。
4. Hybrid Retrieval 的数据组织方式。
5. 大量 Memory 的索引增长情况。
6. SQLite 数据迁移和备份机制。
7. Storage Port 的最小接口边界。
8. 本地 SQLite 数据规模、索引和备份策略。

## 12. 架构结论

Hippora 的存储架构应以统一领域模型为基础，以 Storage Adapter 实现数据库解耦。

SQLite 是当前单机开源版唯一内置支持的数据库。

首版应优先保证个人记忆数据模型正确、事务边界清晰、派生索引可重建，以及跨 Agent 共享和 Scope 边界可靠。