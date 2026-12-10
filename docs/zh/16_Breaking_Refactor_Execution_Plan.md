# HipporaMem — Breaking Refactor 执行计划

**状态：** 执行基线  
**策略：** 先审计、再冻结接口、分阶段替换；不在旧架构上增量堆叠  
**重构分支：** refactor/breaking-cognitive-core

## 1. 执行原则

1. 目标架构优先于旧内部实现；不承诺旧接口和旧 Schema 兼容。
2. 先完成 Stage 0 审计和 Blueprint，未通过审查不开始大规模代码替换。
3. 每个 Stage 独立构建、测试、提交，避免一次性重写导致不可定位的回归。
4. 允许复用成熟算法、测试数据和无耦合实现；不为了“全新”而无意义重写。
5. 不迁移旧数据库数据；重构版本必须明确数据库初始化与备份提示。
6. 先跑通 Core + 一个真实 Agent Adapter + 两个 Domain Policy；扩展功能后置。
7. 任何阶段都不得把用户真实会话或本地数据库提交到 Git。

## 2. 阶段总览

| Stage | 目标 | 主要交付 |
|---|---|---|
| 0 | Repository Audit & Blueprint | 当前基线、依赖图、模块处置矩阵、接口和 Schema 冻结建议 |
| 1 | Foundation Reconstruction | 新 package 骨架、Core Domain、Ports、SQLite Adapter、Migration |
| 2 | Core Memory Engine | Lifecycle、Graph、Operations、FTS5、基础 Retrieval |
| 3 | Agent Adapter | Reader、Parser、Normalizer、Checkpoint、幂等同步 |
| 4 | Domain Policy | Policy Contract、Registry、Project 和 Companion 两个策略 |
| 5 | Extensions Framework | 独立 Extension Contract、Registry、Schema 生命周期 |
| 6 | Interfaces & E2E | HTTP、MCP、端到端测试、文档和发布检查 |

## 3. Stage 0 — Repository Audit & Blueprint

### 工作项
- 记录 default branch、HEAD SHA、Go 版本、目录树、CI 和测试状态。
- 审计 Memory、Entity、Relation、Version、Source、Event、Job、Retrieval、SQLite、HTTP、MCP、Worker 的真实调用关系。
- 对照目标架构识别耦合、重复实现、可复用算法和测试。
- 冻结 Core Domain、Ports、Agent Adapter、Unified Event、Domain Policy、Extension 的职责和接口草案。
- 明确 Core Schema、Checkpoint Schema、Extension Schema 的所有权。
- 评估 Scope、安全、隐私、幂等、文件轮转和 SQLite 并发风险。
- 输出旧模块 KEEP / REWRITE / SPLIT / MERGE / REMOVE / MOVE TO EXTENSION 处置表。

### 交付物
- Repository Audit Report
- Target Architecture Blueprint
- Old-to-New Module Mapping
- Core Schema Proposal
- Interface Contract Proposal
- Risk Register
- Stage 1 Task Breakdown

### 验收
- 审计基于当前 HEAD，而不是历史截图或旧报告。
- 所有目标模块都有唯一职责和依赖方向。
- 所有未决事项明确标注，不把假设伪装成事实。
- Stage 1 可以拆成小型、可测试的 PR。

## 4. Stage 1 — Foundation Reconstruction

### 工作项
- 建立新目录和 package 边界。
- 定义 Memory、MemoryRelation、MemoryOperation、Scope 等纯领域类型。
- 定义 Storage Ports 和 UnitOfWork。
- 实现 SQLite Adapter、WAL 配置、Migration Runner。
- 创建最小 Core Schema：memories、memory_relations、memory_operations、memory_fts。
- 建立架构依赖测试，禁止 Core 导入 SQLite 驱动。

### 验收
- Core Domain 不依赖数据库或外部 SDK。
- SQLite Repository CRUD 和事务测试通过。
- FTS 索引更新与删除一致。
- Migration 可从空库重复验证，版本顺序明确。
- `go test ./...`、`go vet ./...` 通过。

## 5. Stage 2 — Core Memory Engine

### 工作项
- 实现 Memory Create / Get / Update / Merge / Soft Delete。
- 实现关系创建、查询和删除约束。
- 实现 Memory Operation 幂等记录。
- 实现重要度、置信度、访问统计和生命周期策略。
- 实现 FTS5 Keyword Retrieval。
- 实现 RRF 融合和有界 Graph Expansion。
- 定义 ModelProvider、EmbeddingProvider；按需复用已有向量能力。
- 实现 Scope 过滤和 Context Assembly。

### 验收
- 同一幂等键重复执行不会产生重复 Memory。
- 删除记忆不会从 FTS、向量或关系扩展结果重新出现。
- 跨 Scope 查询不存在越权泄露。
- Retrieval 可在没有 Embedding Provider 时正常降级。
- 单元测试覆盖生命周期和检索边界。

## 6. Stage 3 — Agent Adapter & Unified Event

### 工作项
- 定义 Adapter Contract、SessionRef、Cursor、RawRecord、SessionEvent、SourceLocator。
- 实现 Discovery / Reader / Parser / Normalizer / Runtime。
- 实现 CheckpointStore 和源文件指纹。
- 首个真实 Adapter 先选择一个格式稳定、可获得测试样本的 Agent。
- 验证追加写入、重复读取、文件截断、文件轮转、损坏记录和权限错误。
- 确保 Raw Session 只读且不复制进 HipporaMem。

### 验收
- 从真实 Session 增量读取并生成标准事件。
- 同一来源事件重放不重复写入 Memory。
- Core 写入成功但 Checkpoint 更新失败时可安全重试。
- 源文件重写/轮转不会静默跳过数据。
- 日志和数据库不含完整原始会话正文。

## 7. Stage 4 — Domain Policy

### 工作项
- 定义 MemoryType、ExtractionPolicy、RelationPolicy、RetrievalPolicy。
- 建立静态 Policy Registry 和默认策略。
- 实现 Project Development Policy。
- 实现 Emotional Companion Policy。
- 构造独立的领域测试数据集与期望记忆。
- 验证相同事件输入在不同策略下产生不同候选，但写入相同 Core Model。

### 验收
- 两个策略不需要修改 Core 代码即可运行。
- Policy 不直接访问数据库、文件系统或 Agent Parser。
- 领域关系类型由策略声明，Core 负责通用持久化和遍历。
- 策略缺失或配置错误时有明确失败行为。

## 8. Stage 5 — Extensions Framework

### 工作项
- 定义 Extension Contract、Registry、Manifest/Metadata 和生命周期。
- 定义独立 Migration Namespace。
- 增加启用/禁用配置和依赖检查。
- 先实现一个最小示例 Extension 验证隔离。
- Evidence、Versioning、Notes/Wiki、Dreaming 分别排期，不同时实现。

### 验收
- 所有扩展禁用时 Core 正常启动。
- 启用一个 Extension 不改变 Core Schema。
- Extension Migration 可独立执行和验证。
- Extension 停止/初始化失败不会破坏 Core 的基础 Memory 操作。
- 不使用动态 Go plugin 加载。

## 9. Stage 6 — HTTP / MCP / E2E

### 工作项
- 基于新 Application API 重写 HTTP Handler。
- MCP Tools 调用相同 Application Use Cases。
- 验证 API 与 MCP 的 Scope 和错误语义一致。
- 完成 Agent → Event → Policy → Core → SQLite → Retrieval 的端到端测试。
- 更新 README、配置示例、部署说明、安全说明和中英文文档。
- 删除已确认废弃的旧实现和旧 Schema 代码。

### 验收
- HTTP 与 MCP 共用同一应用服务，不复制业务逻辑。
- 单机启动、关闭、重启和数据库恢复流程可验证。
- E2E 覆盖两个 Domain Policy 和至少一个 Agent Adapter。
- CI 包含 Unit、Integration、Race、Vet 和 Architecture Tests。
- 发布说明明确 Breaking Change 和旧数据库不可直接复用。

## 10. 测试矩阵

| 类别 | 必测场景 |
|---|---|
| Core Domain | 创建、更新、合并、删除、衰减、关系约束 |
| Storage | 事务回滚、WAL、并发读写、Migration、FTS 一致性 |
| Idempotency | 重复事件、重复操作、Checkpoint 重试 |
| Agent Adapter | 增量读取、截断、轮转、坏记录、权限变化 |
| Domain Policy | Project / Companion 输出差异与 Core 复用 |
| Extensions | 独立启停、Migration 隔离、无扩展启动 |
| Retrieval | FTS、RRF、Graph Expansion、Scope、删除过滤 |
| Interfaces | HTTP/MCP 行为一致、错误映射、上下文过滤 |
| Privacy | Raw Session 不复制、日志脱敏、Locator 隐私 |

## 11. PR 拆分建议

- PR 0：Stage 0 Audit & Architecture Blueprint（文档和审计，不改生产代码）。
- PR 1：Foundation — Core Domain / Ports / SQLite Adapter。
- PR 2：Core Memory Lifecycle / Graph / Operations。
- PR 3：FTS5 / Retrieval / RRF / Graph Expansion。
- PR 4：Agent Adapter Contract / Runtime / Checkpoint。
- PR 5：首个 Agent Adapter 和端到端同步。
- PR 6：Domain Policy Contract + Project Policy。
- PR 7：Companion Policy + 双领域验证。
- PR 8：Extension Framework。
- PR 9：HTTP / MCP 重接入、清理旧实现和发布文档。

每个 PR 应保持可构建、可测试、可审查。必要时可将阶段拆成更小的 PR，不应为了编号完整而合并无关改动。

## 12. 风险与缓解

| 风险 | 缓解 |
|---|---|
| 旧模块职责交叉 | Stage 0 做调用链审计，不按文件名机械迁移 |
| Checkpoint 与 Memory 非原子 | 稳定来源键 + 幂等 Operation + 可重放测试 |
| Agent 文件格式变化 | Adapter 版本化解析器、指纹检测、坏记录隔离 |
| SQLite 并发写入 | 单写者策略、短事务、Busy Timeout、压力测试 |
| Domain Policy 膨胀 | 策略只表达规则，模型调用和持久化留在 Runtime/Core |
| Extension 侵入 Core | 独立 Schema、公共 API、架构测试 |
| 检索召回质量 | 独立评测集和可解释检索 Trace |
| 隐私泄露 | 默认不持久化 Raw Event，日志脱敏，Locator 最小化 |

## 13. 完成定义

重构完成必须同时满足：
- Core 可独立运行，不依赖 Agent Adapter、Domain Policy 或 Extension。
- 至少一个 Agent Adapter 可增量读取真实 Session。
- Unified Event 仅内存流转。
- Project 与 Companion 两个 Policy 共用 Core。
- Extension 可独立启停，禁用时 Core 正常。
- Storage Port 与 SQLite Adapter 解耦。
- Retrieval 和 Scope 过滤通过测试。
- HTTP / MCP 使用同一 Application API。
- CI 与双语文档完整。
- Breaking Change、数据重建和备份说明清晰。

## 14. 当前执行状态

本次 PR 交付 Stage 0 的架构与执行基线文档。它不代表 Stage 0 代码审计已经完成，也不代表生产代码已经重构。

下一步：基于当前仓库 HEAD 执行完整 Repository Audit，补齐模块处置矩阵与 Stage 1 可执行任务，再开始代码变更。
