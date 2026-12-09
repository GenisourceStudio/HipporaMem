# Hippora — 术语表

**文档版本：** v1.0  
**文档状态：** 术语基线  
**用途：** 统一产品、架构、研发和评测中的术语定义

---

## 1. 产品与架构术语

| 英文术语 | 中文术语 | 定义 |
|---|---|---|
| Cognitive Engine | 认知引擎 | 使 AI Agent 能够记忆、学习、关联和演化的核心系统 |
| Cognitive Infrastructure | 认知基础设施 | 为 Agent 提供认知能力的底层基础设施 |
| Cognitive Core | 认知核心 | Hippora 中承载记忆和认知领域逻辑的核心模块 |
| Agent Runtime | Agent 运行时 | 负责 Agent 执行、状态管理和任务调度的运行环境 |
| Modular Monolith | 模块化单体 | 在一个部署单元中保持清晰模块边界的架构 |
| Domain Model | 领域模型 | 表达业务对象、规则和关系的模型 |
| Application Layer | 应用层 | 负责编排业务用例和控制事务的层 |
| Infrastructure Layer | 基础设施层 | 提供数据库、模型、索引和任务处理等技术能力的层 |
| Deployment Layer | 部署层 | 负责具体运行环境和部署实现的层 |
| Ports and Adapters | 端口与适配器架构 | 通过接口隔离领域逻辑和外部技术实现的架构模式 |
| Adapter | 适配器 | 将外部技术或服务转换为内部接口实现的组件 |
| Repository | 仓储 | 封装领域对象持久化和查询的接口 |
| Storage Abstraction | 存储抽象 | 隔离领域逻辑与具体数据库实现的机制 |

## 2. 记忆模型术语

| 英文术语 | 中文术语 | 定义 |
|---|---|---|
| Memory | 记忆 | Hippora 管理的结构化认知信息 |
| Memory Record | 记忆记录 | 一条具体的持久化记忆 |
| Memory Model | 记忆模型 | 描述记忆结构、类型和属性的模型 |
| Unified Memory Model | 统一记忆模型 | 在同一份个人记忆空间中供多个本地 Agent 使用的统一领域模型 |
| Working Memory | 工作记忆 | 当前任务或短期交互中需要使用的信息 |
| Episodic Memory | 情景记忆 | 描述具体事件、经历和交互的信息 |
| Semantic Memory | 语义记忆 | 描述事实、概念和稳定知识的信息 |
| Procedural Memory | 程序性记忆 | 描述如何完成某项任务或操作的信息 |
| Relational Memory | 关系记忆 | 描述实体、事件和记忆之间关系的信息 |
| Cognitive Type | 认知类型 | 表示记忆在认知系统中发挥的功能 |
| Content Category | 内容类别 | 表示记忆所表达的内容主题 |
| Preference | 偏好 | 用户或 Agent 的稳定倾向 |
| Project Fact | 项目事实 | 项目中已经确认的事实 |
| Decision | 决策 | 已经作出的方案或选择 |
| Lesson | 经验教训 | 从实践中获得的知识 |
| Procedure | 操作流程 | 完成某项任务的方法和步骤 |
| Task Summary | 任务摘要 | 对任务过程或结果的总结 |
| Goal | 目标 | 希望实现的结果 |
| Constraint | 约束 | 限制方案或行为的条件 |
| Profile Fact | 用户档案事实 | 关于用户或主体的事实信息 |

## 3. 记忆形成术语

| 英文术语 | 中文术语 | 定义 |
|---|---|---|
| Memory Formation | 记忆形成 | 从事件或经验中产生候选记忆的过程 |
| Event | 事件 | Agent 或外部系统产生的交互或业务事件 |
| Event Ingestion | 事件接入 | 将外部事件提交到 Hippora |
| Extraction | 信息提取 | 从输入内容中识别值得保存的信息 |
| Candidate Memory | 候选记忆 | 尚未正式接受的记忆 |
| Classification | 分类 | 为记忆分配认知类型和内容类别 |
| Validation | 校验 | 验证候选记忆的结构和业务规则 |
| Structured Output | 结构化输出 | 模型按照预定义 Schema 返回的数据 |
| Rules-first | 规则优先 | 优先使用确定性规则处理简单任务 |
| Model Router | 模型路由器 | 根据任务和策略选择模型的组件 |
| Provider Adapter | 服务商适配器 | 对接具体模型服务商的组件 |
| Prompt Version | 提示词版本 | 记录模型任务所使用的 Prompt 版本 |
| Batch Processing | 批处理 | 将多个任务合并处理以提高效率 |
| Idempotency | 幂等性 | 同一操作重复执行不会造成重复副作用 |

## 4. 来源与知识关联术语

| 英文术语 | 中文术语 | 定义 |
|---|---|---|
| Source | 来源 | 记忆所依据的原始信息来源 |
| Provenance | 来源溯源 | 追踪记忆产生依据和形成过程的能力 |
| Evidence | 证据 | 支持或反驳某条记忆的信息 |
| Evidence Pointer | 证据位置 | 定位来源中具体内容的位置 |
| Entity | 实体 | 人、项目、产品、组织等具有独立身份的对象 |
| Relation | 关系 | 实体、记忆或事件之间的关联 |
| Entity Recognition | 实体识别 | 从内容中识别实体 |
| Relation Extraction | 关系抽取 | 从内容中识别对象之间的关系 |
| Knowledge Graph | 知识图谱 | 以实体和关系构成的知识网络 |
| Memory Network | 记忆网络 | 记忆之间形成的关联结构 |
| Canonical Name | 标准名称 | 实体在系统中使用的规范名称 |

## 5. 检索术语

| 英文术语 | 中文术语 | 定义 |
|---|---|---|
| Retrieval | 检索 | 根据当前任务从记忆中寻找相关信息 |
| Exact Lookup | 精确查询 | 根据明确 ID 或标识查询记录 |
| Keyword Retrieval | 关键词检索 | 根据关键词匹配记忆 |
| Full-text Search | 全文检索 | 对文本内容执行索引搜索 |
| Vector Retrieval | 向量检索 | 通过向量相似度查找语义相关内容 |
| Hybrid Retrieval | 混合检索 | 综合多种检索方式获取候选结果 |
| Embedding | 向量嵌入 | 将文本或其他内容转换为向量表示 |
| Embedding Model | 嵌入模型 | 生成向量表示的模型 |
| Candidate Fusion | 候选融合 | 合并不同检索路由的候选结果 |
| Reciprocal Rank Fusion | 倒数排名融合 | 根据多个排序列表的排名合并结果的方法 |
| Reranking | 重排序 | 对初步检索结果进行进一步排序 |
| Deduplication | 去重 | 识别并处理重复记忆 |
| Diversity Selection | 多样性选择 | 避免最终结果集中于单一主题 |
| Temporal Retrieval | 时间检索 | 根据事实有效时间查询记忆 |
| Multi-hop Retrieval | 多跳检索 | 通过多个关联对象获取目标信息 |
| Query Understanding | 查询理解 | 分析用户查询的意图和条件 |
| Query Rewrite | 查询改写 | 将原始查询转换为更适合检索的表达 |

## 6. 上下文与认知演化术语

| 英文术语 | 中文术语 | 定义 |
|---|---|---|
| Context Assembly | 上下文组装 | 将相关记忆组织为 Agent 可使用的上下文 |
| Context Bundle | 上下文包 | 结构化的记忆上下文返回对象 |
| Token Budget | Token 预算 | 分配给记忆上下文的 Token 上限 |
| Context Relevance | 上下文相关性 | 返回上下文与当前任务的相关程度 |
| Memory Consolidation | 记忆整合 | 将多条相关记忆整理为更高层次知识 |
| Knowledge Abstraction | 知识抽象 | 从具体事实和经验中提取通用知识 |
| Memory Evolution | 记忆演化 | 记忆随着新证据和时间变化的过程 |
| Reinforcement | 记忆强化 | 新证据进一步支持已有记忆 |
| Decay | 记忆衰减 | 降低记忆的优先级或重新评估其可信程度 |
| Expiration | 记忆过期 | 记忆超过其事实有效期限 |
| Forgetting | 遗忘 | 按策略停止使用或删除记忆 |
| Conflict Detection | 冲突检测 | 识别记忆之间的不一致 |
| Conflict Resolution | 冲突解决 | 确定如何处理不一致信息 |
| Supersession | 替代 | 新记忆取代旧记忆的当前有效地位 |
| Versioning | 版本管理 | 保存记忆内容及其变化历史 |
| Lifecycle | 生命周期 | 记忆从产生到归档或删除的完整过程 |

## 7. 生命周期状态术语

| 英文状态 | 中文状态 | 定义 |
|---|---|---|
| candidate | 候选 | 尚未正式接受 |
| pending_review | 待审核 | 需要进一步确认 |
| active | 生效 | 当前可参与默认检索 |
| superseded | 已替代 | 已被新记忆替代 |
| archived | 已归档 | 保留但不参与默认检索 |
| expired | 已过期 | 超过有效时间 |
| rejected | 已拒绝 | 未被系统接受 |
| deleted | 已删除 | 不允许再被检索和恢复 |

## 8. 数据存储与索引术语

| 英文术语 | 中文术语 | 定义 |
|---|---|---|
| Canonical Data | 权威数据 | 决定系统真实状态的数据 |
| Derived Data | 派生数据 | 从权威数据生成的数据 |
| Storage Adapter | 存储适配器 | 对接具体数据库的实现 |
| Transaction | 事务 | 保证一组数据库操作一致性的机制 |
| Migration | 数据迁移 | 数据结构版本升级过程 |
| Full-text Index | 全文索引 | 支持关键词搜索的索引 |
| Vector Index | 向量索引 | 支持向量相似度查询的索引 |
| Search Cache | 检索缓存 | 缓存检索结果的机制 |
| Outbox | 事件发件箱 | 保证事务提交后异步任务可靠投递的模式 |
| Job Queue | 任务队列 | 管理待处理后台任务的机制 |
| Background Worker | 后台工作进程 | 执行异步任务的组件 |
| Dead Letter | 死信 | 多次失败后进入特殊处理状态的任务 |
| Data Integrity | 数据完整性 | 数据在创建、更新和删除过程中保持正确的能力 |

## 9. 接口与集成术语

| 英文术语 | 中文术语 | 定义 |
|---|---|---|
| API | 应用程序接口 | 外部系统访问 Hippora 的标准接口 |
| SDK | 软件开发工具包 | 封装 API 调用的开发者工具 |
| MCP | 模型上下文协议 | Agent 与外部工具或上下文服务交互的协议 |
| MCP Server | MCP 服务端 | 向 Agent 暴露 Hippora 工具能力的服务 |
| Agent Adapter | Agent 适配器 | 适配具体 Agent 事件和接入方式的组件 |
| HTTP REST | HTTP REST 接口 | 基于 HTTP 的资源接口 |
| API Key | 接口密钥 | 用于 API 身份认证的凭证 |
| Service Account | 服务账号 | 用于系统间调用的独立身份；不属于当前单机版产品模型 |
| API Versioning | API 版本管理 | 控制接口兼容性和演进的机制 |

## 10. 个人记忆空间与 Scope 术语

| 英文术语 | 中文术语 | 定义 |
|---|---|---|
| Personal Memory Space | 个人记忆空间 | 单个本地用户在一个 Hippora 实例中的统一记忆空间 |
| Project | 项目 | 组织记忆的业务或任务范围 |
| Scope | 作用范围 | 表达记忆适用范围和检索可见边界 |
| ScopeType | 作用域类型 | personal、project 或 agent_private |
| Personal / Global | 个人全局记忆 | 同一 Hippora 实例中的所有已接入 Agent 默认共享的记忆 |
| Project Scope | 项目作用域 | 仅对当前 Project 上下文可见的记忆 |
| Agent-private | Agent 专属记忆 | 仅对指定 Agent 可见的记忆 |
| AgentID Provenance | Agent 来源追踪 | 记录记忆创建或请求来源的 Agent 标识，不表示默认访问隔离 |
| Authentication | 身份认证 | 确认调用者身份 |
| Authorization | 访问授权 | 确认调用者是否有权执行操作 |
| RBAC | 基于角色的访问控制 | 通过角色分配权限 |
| Least Privilege | 最小权限原则 | 只授予完成任务所需的权限 |
| Privacy by Default | 默认隐私保护 | 默认采用较严格的数据保护策略 |
| Data Minimization | 数据最小化 | 仅收集和保存必要数据 |
| Audit Log | 审计日志 | 记录重要操作及其执行结果 |
| Prompt Injection | 提示词注入 | 恶意内容试图操纵模型行为 |
| Memory Poisoning | 记忆污染 | 错误或恶意信息进入长期记忆 |
| Data Retention | 数据保留策略 | 定义数据保存期限和清理规则 |
| Secure Deletion | 安全删除 | 确保删除内容无法通过正常系统路径重新访问 |

## 11. 评测术语

| 英文术语 | 中文术语 | 定义 |
|---|---|---|
| Evaluation | 评测 | 对系统能力进行可重复测试 |
| Evaluation Dataset | 评测数据集 | 用于测试的标准数据集合 |
| Ground Truth | 标准答案 | 用于比较系统结果的正确标注 |
| Precision | 精确率 | 返回结果中正确结果所占比例 |
| Recall | 召回率 | 应找到的正确结果中实际找到的比例 |
| F1 Score | F1 分数 | 精确率与召回率的调和平均 |
| Precision@K | 前 K 项精确率 | 前 K 条结果中的相关比例 |
| Recall@K | 前 K 项召回率 | 前 K 条结果覆盖相关记忆的比例 |
| MRR | 平均倒数排名 | 衡量第一个正确结果出现位置 |
| nDCG | 归一化折损累计增益 | 衡量排序结果的相关性质量 |
| Latency | 延迟 | 请求处理耗时 |
| P50 | 第 50 百分位延迟 | 中位数延迟 |
| P95 | 第 95 百分位延迟 | 95% 请求能够达到的延迟边界 |
| Cost per Operation | 单次操作成本 | 每次记忆操作的资源或模型成本 |
| Regression Test | 回归测试 | 验证修改是否破坏既有能力 |
| Evaluation Harness | 评测执行框架 | 统一运行测试和计算指标的工具 |

## 12. 产品路线图术语

| 英文术语 | 中文术语 | 定义 |
|---|---|---|
| Technical Validation | 技术验证 | 正式开发前验证关键技术假设 |
| Memory Foundation | 记忆基础能力 | Hippora 首个核心产品能力集合 |
| Memory Intelligence | 记忆智能 | 记忆分类、更新、冲突和生命周期智能 |
| Knowledge Consolidation | 知识整合 | 从分散记忆中形成更高层次知识 |
| Cognitive Intelligence | 认知智能 | 动态检索、关联和自适应上下文能力 |
| Cognitive Platform | 认知平台 | 面向开发者和企业的完整认知基础设施 |
| Proof of Concept | 概念验证 | 验证某项技术或方案是否可行 |
| Architecture Decision Record | 架构决策记录 | 记录架构选择及其原因的文档 |
| Acceptance Criteria | 验收标准 | 判断任务是否完成的条件 |
| Technical Debt | 技术债务 | 为短期交付而引入的长期维护成本 |

## 13. 术语使用规则

### 13.1 双轴分类不能混用

Cognitive Type 和 Content Category 是两个独立维度。

例如：

一条记忆可以是：

- Cognitive Type：Semantic
- Content Category：Project Fact

不能将 Project Fact 当成 Cognitive Type。

### 13.2 Memory 与 Knowledge 的区别

Memory 表示系统保存的记忆单元。

Knowledge 表示从事实、经验和记忆中形成的知识内容。

Memory 不一定都是经过整合的知识。

### 13.3 Retrieval 与 RAG 的区别

Retrieval 是 Hippora 的核心能力之一。

RAG 是一种将检索结果提供给模型使用的技术模式。

Hippora 不应被定义为单纯的 RAG 系统。

### 13.4 Memory Consolidation 与 Summarization 的区别

Summarization 是摘要生成。

Memory Consolidation 是更广泛的记忆整合过程，包含去重、关联、冲突处理、经验抽取和知识抽象。

### 13.5 Agent 与 Hippora 的职责边界

Agent 负责：

- Planning
- Reasoning
- Tool Calling
- Task Execution
- External Actions

Hippora 负责：

- Memory Formation
- Memory Management
- Memory Association
- Memory Retrieval
- Memory Consolidation
- Memory Evolution
- Context Assembly

### 13.6 术语变更

新增或修改核心术语时，应同步更新：

- 领域模型。
- PRD。
- 架构文档。
- API Schema。
- 数据库 Schema。
- 评测数据集。
- 英文版文档。

不得在不同文档中使用不同名称描述同一个核心领域对象。