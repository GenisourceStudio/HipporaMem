# Hippora — 统一记忆模型

**版本：** 1.0  
**状态：** 拟议领域模型

## 1. 目的

统一记忆模型定义了 Hippora 所有版本和集成所使用的通用领域表示。

它提供了一种稳定的抽象，适用于单机个人记忆空间中的多个 Agent 和不同集成：

- 本地 Hippora 服务与多个 Agent 客户端
- SQLite 与本地索引适配器
- 不同的 LLM 提供商
- 不同的嵌入（embedding）提供商
- 不同的 AI Agent 运行时
- 不同的检索实现

该模型描述的是记忆的含义与生命周期，而非物理数据库的实现。

## 2. 领域建模原则

### 2.1 记忆并非唯一的领域对象

Hippora 不应把每一个概念都表示为一个通用的 Memory 对象。

领域模型应区分：

- Memory（记忆）
- Memory Version（记忆版本）
- Source（来源）
- Event（事件）
- Entity（实体）
- Relation（关系）
- Embedding Reference（嵌入引用）
- Conflict（冲突）
- Job（任务）
- Retrieval Trace（检索追踪）
- Evaluation Run（评估运行）

### 2.2 将领域数据与派生数据分离

规范领域记录是权威的。

派生数据包括：

- 全文索引
- 向量索引
- 缓存的检索结果
- 巩固后的摘要
- 搜索元数据

在可行的情况下，派生数据应能够被重建。

### 2.3 显式作用域

每条记忆都必须有明确的可见性范围。单机版只有一个本地用户和一份个人记忆空间；Scope 负责区分 Personal、Project 和 Agent-private。

AgentID 是来源和请求主体元数据，不是记忆所有权字段。Scope 是检索可见性约束，不应被描述为抵御本机恶意进程的安全沙箱。

## 3. 核心领域对象

### 3.1 Memory（记忆）

被保留的核心知识单元。

建议字段：

| 字段 | 描述 |
|---|---|
| id | 记忆的唯一标识符 |
| scope_type | personal / project / agent_private |
| agent_id | 创建记忆的来源 Agent |
| project_id | 关联的项目 |
| cognitive_type | 认知功能分类 |
| content_category | 语义内容分类 |
| content | 人类可读的记忆内容 |
| normalized_content | 规范化后的表示 |
| confidence | 对该记忆的置信度 |
| importance | 预期的有用性或重要性 |
| status | 生命周期状态 |
| valid_from | 事实有效期的起始 |
| valid_until | 事实有效期的结束 |
| created_at | Hippora 记录该记忆的时间 |
| updated_at | 最后更新时间 |
| last_accessed_at | 最后检索时间 |
| access_count | 检索次数 |
| supersedes_memory_id | 被本记忆取代的记忆 |
| metadata | 可扩展的元数据 |

### 3.2 MemoryVersion（记忆版本）

存储一条记忆的历史。

建议字段：

- id
- memory_id
- version_no
- content
- status
- change_reason
- created_at
- created_by
- metadata

记忆版本应使重要的变更可被审查。

### 3.3 Source（来源）

表示支撑一条记忆的起源或证据。

建议字段：

- id
- source_type
- source_ref
- event_at
- actor
- evidence_pointer
- trust_level
- raw_content_retained
- lineage
- created_at

可能的来源类型：

- conversation（对话）
- user_instruction（用户指令）
- tool_result（工具结果）
- agent_observation（智能体观察）
- imported_record（导入记录）
- consolidation_output（巩固输出）

默认的隐私策略应保留来源引用和证据元数据，而非复制所有原始对话。

### 3.4 Event（事件）

表示 Hippora 接收到的一次输入事件。

建议字段：

- id
- scope_type
- agent_id
- project_id
- event_type
- source_ref
- idempotency_key
- payload_hash
- occurred_at
- received_at
- metadata

一个 Event 并不自动成为一条 Memory。

有些事件根本不会产生任何记忆。

### 3.5 Entity（实体）

表示一个可识别的对象或概念。

示例：

- 人（Person）
- 组织（Organization）
- 项目（Project）
- AI Agent
- 工具（Tool）
- 产品（Product）
- 概念（Concept）

建议字段：

- id
- entity_type
- canonical_name
- normalized_name
- aliases
- metadata
- created_at
- updated_at

### 3.6 Relation（关系）

表示记忆或实体之间的一种带类型连接。

建议字段：

- id
- from_object_id
- from_object_type
- to_object_id
- to_object_type
- relation_type
- confidence
- source_id
- created_at
- metadata

建议的关系类型：

| 类型 | 含义 |
|---|---|
| supports | 提供支撑性证据 |
| contradicts | 与另一主张相矛盾 |
| supersedes | 取代一条更早的事实 |
| refines | 补充细节或限定条件 |
| duplicates | 表示实质上相同的信息 |
| derived_from | 派生自另一条记录 |
| related_to | 一般性关系 |
| mentions | 指代某个实体 |

### 3.7 EmbeddingRef（嵌入引用）

表示由一条记忆生成的向量。

建议字段：

- id
- memory_id
- provider
- model
- dimensions
- vector_ref
- content_hash
- created_at

该模型不应假设向量数据必须与规范记忆记录存储在同一个数据库中。

### 3.8 Conflict（冲突）

表示一个未解决或已解决的分歧。

建议字段：

- id
- memory_id
- candidate_memory_id
- conflict_type
- status
- analysis
- resolution
- resolved_by
- resolved_at
- created_at

### 3.9 Job（任务）

表示异步工作。

示例：

- 提取（Extraction）
- 嵌入（Embedding）
- 去重（Deduplication）
- 冲突分析（Conflict analysis）
- 巩固（Consolidation）
- 索引刷新（Index refresh）
- 过期（Expiry）
- 清理（Cleanup）

建议字段：

- id
- job_type
- idempotency_key
- status
- payload
- attempt_count
- available_at
- locked_at
- last_error
- created_at
- updated_at

### 3.10 RetrievalTrace（检索追踪）

记录检索结果是如何被选出的。

建议字段：

- id
- request_id
- scope
- query_hash
- retrieval_routes
- candidate_ids
- selected_ids
- token_budget
- latency
- created_at

原始查询的保留应是可配置的。

### 3.11 EvaluationRun（评估运行）

表示一次评估执行。

建议字段：

- id
- suite_name
- dataset_version
- configuration
- metrics
- started_at
- completed_at

## 4. 记忆分类

Hippora 使用两个相互独立的分类轴。

### 4.1 认知类型（Cognitive Type）

| 类型 | 描述 |
|---|---|
| Working（工作） | 当前任务的短生命周期上下文 |
| Episodic（情节） | 特定的体验和事件 |
| Semantic（语义） | 一般事实与知识 |
| Procedural（程序） | 关于"如何做"的知识 |
| Relational（关系） | 面向关系的知识 |

### 4.2 内容类别（Content Category）

| 类别 | 描述 |
|---|---|
| Preference（偏好） | 偏好与选择 |
| Project Fact（项目事实） | 与项目相关的事实 |
| Decision（决策） | 决策及其理由 |
| Lesson（经验教训） | 习得的教训 |
| Procedure（流程） | 可复用的流程 |
| Task Summary（任务总结） | 任务结果总结 |
| Goal（目标） | 目标 |
| Constraint（约束） | 限制与条件 |
| Profile Fact（画像事实） | 稳定的画像信息 |

这两个轴不得被合并。

## 5. Scope 模型

单机版在一个本地个人记忆空间中支持三类可见范围：

| ScopeType | 语义 | 默认可见范围 |
|---|---|---|
| Personal / Global | 个人长期事实、偏好与习惯 | 同一 Hippora 实例中的所有已接入 Agent |
| Project | 特定项目的知识、约束与决策 | 处于同一 Project 上下文的 Agent |
| Agent-private | 明确限定给某个 Agent 的信息 | 指定 Agent |

核心字段：

- scope_type：记忆可见性类型。
- agent_id：创建或请求该记忆的 Agent，用于溯源；仅在 agent_private 范围内用于限定可见 Agent。
- project_id：Project 范围的标识。

Personal 记忆默认跨 Agent 共享。不能仅因记忆记录了 AgentID 就把它过滤为 Agent-private。

## 6. 置信度与重要性

置信度与重要性是两个不同的概念。

### 置信度（Confidence）

衡量可用证据对这条记忆的支撑程度。

潜在因素：

- 来源的明确性
- 来源的可靠性
- 提取置信度
- 独立的佐证
- 相互矛盾的证据

### 重要性（Importance）

衡量保留该信息的预期价值。

潜在因素：

- 长期有用性
- 与活跃项目的相关性
- 用户的反复强调
- 对未来任务的适用性
- 遗忘所带来的后果

这两个字段都不应被视为绝对真理。

## 7. 时间模型

Hippora 必须区分记录时间与事实时间。

| 字段 | 含义 |
|---|---|
| created_at | Hippora 记录该记忆的时间 |
| updated_at | 记录最后被更改的时间 |
| valid_from | 事实开始成立的时间 |
| valid_until | 事实停止成立的时间 |
| last_accessed_at | 记忆最后一次被检索的时间 |

示例：

一个用户可能在一月使用产品 A，在三月使用产品 B。

三月的事实并不意味着一个月的事实是虚假的。这些事实描述的是不同的时间段。

时间检索必须保留这种区分。

## 8. 生命周期状态

建议的状态：

- candidate（候选）
- pending_review（待审核）
- active（活跃）
- superseded（已取代）
- archived（已归档）
- expired（已过期）
- rejected（已拒绝）
- deleted（已删除）

生命周期策略决定了哪些状态流转是被允许的。

已删除的记忆必须立即从检索中排除。

## 9. 来源与谱系

一条记忆可能来源于：

- 显式的用户陈述
- 一次对话
- 一个工具结果
- 一次智能体观察
- 一条导入的结构化记录
- 一次巩固过程

一条被巩固的记忆可能有多条来源记忆。

Hippora 应保留谱系链条，以便开发者能够审查一条知识条目是如何被创建出来的。

## 10. 领域不变量

1. 一条 Memory 必须有归属者和作用域。
2. 一条 Memory 必须有一个认知类型。
3. 一条 Memory 必须有一个主要的内容类别。
4. 一条 Memory 应当有来源，除非它是在没有来源的情况下被显式创建的。
5. 置信度与重要性不得被混为一谈。
6. 事实有效性必须能够与记录时间戳区分开来。
7. 版本必须保留有意义的历史变更。
8. 关系必须是带类型的。
9. 已删除的记忆不得被检索到。
10. 被巩固的记忆必须保留谱系。

## 11. Schema 演进

- 领域 Schema 必须版本化。
- 数据库迁移必须是显式的。
- 分类法的变更需要迁移映射。
- 未知的可选元数据不应破坏核心解析。
- 在可行的情况下应保持 API 兼容性。
- 存储适配器必须实现相同的领域语义。

## 12. 开放的设计问题

- Entity 应包含在首个版本中，还是在阶段 2 引入？
- Relation 应是一个统一的多态对象，还是分离的记忆 / 实体关系模型？
- 置信度应如何在不同提取模型之间进行校准？
- 哪些元数据字段应当标准化，哪些应当可扩展？
- 哪些领域对象需要不可变版本历史？
