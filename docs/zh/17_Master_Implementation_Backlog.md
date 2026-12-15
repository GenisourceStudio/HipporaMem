# HipporaMem — Master Implementation Backlog

**状态：** 主任务清单基线（随 PR #29 实现持续更新）  
**范围：** 单机开源版 Breaking Refactor  
**配套文档：** [总体架构](15_Breaking_Refactor_Architecture.md) · [阶段执行计划](16_Breaking_Refactor_Execution_Plan.md)  
**说明：** 本清单是唯一任务状态来源和验收索引，不代表每个条目都已逐文件审计。状态变更必须有当前 PR HEAD 上的代码、测试、CI 或真实环境证据。架构边界以配套 Breaking Refactor Architecture 为准；近期阶段顺序以 Execution Plan 为准。

## 1. 状态定义与交付原则

- **已实现**：代码和自动化验证存在；不自动等于生产环境验收。
- **待真实验收**：基础代码/合成测试存在，但真实 Provider、数据或运行环境尚未验证。
- **部分实现**：有基础实现，能力、边界或集成不完整。
- **未实现**：目标能力尚未交付。
- **待审计**：需要核对当前 HEAD、调用路径和测试，不能只凭旧 Roadmap 判定。

每个任务有唯一 ID、依赖、验收条件和状态证据。每个 Stage 的代码、测试和中英文文档放在一个 Commit。CI 通过不等于真实数据验收。Raw Agent Session 不持久化到 Core；仅 Policy 选中的事件正文可按配置发送给 LLM Provider。不得删除用户 Core DB/Checkpoint 来规避错误。

## 2. P0 — 真实数据链路

| ID | 任务 | 状态 | 依赖 | 验收条件 |
|---|---|---|---|---|
| PIPE-001 | 修复 Extraction JSON Decoder | 阻塞/待修复 | Extractor | 支持实体数组与对象形态；非法结构明确失败；不产生错误 Memory |
| PIPE-002 | Extraction Schema 与候选校验加固 | 部分实现 | PIPE-001 | 缺字段、类型错误、空候选、额外字段、截断响应均有测试 |
| PIPE-003 | 真实 Pi Workspace Sync | 待真实验收 | PIPE-001/002 | 真实 Session 进入 Core；Scope 正确；源文件只读 |
| PIPE-004 | Checkpoint 断点续跑 | 待真实验收 | PIPE-003 | 中断后不丢事件、不重复创建、不跳过未完成记录 |
| PIPE-005 | Core 数据与来源审计 | 待真实验收 | PIPE-003 | 验证数量、类型、Scope、SourceRef、幂等和隐私边界 |
| PIPE-006 | Ollama Vector 初始化与重建 | 待真实验收 | PIPE-003/005 | Namespace/Digest、数量、维度和版本一致；重建可恢复 |
| PIPE-007 | Bootstrap 完整 E2E | 待真实验收 | PIPE-003..006 | audit/status/sync/search 全链路通过并记录环境与限制 |

**当前阻塞：** 最近一次真实 Sync 中，Provider 返回 candidates[].entities 为 object，而 Go 解码器期待 []string。修复并通过 CI 前不要重跑 Sync；保留现有 Core DB 和 per-record Checkpoint，修复后安全重试。

## 3. P1 — Retrieval 与 Vector

| ID | 任务 | 状态 | 依赖 | 验收条件 |
|---|---|---|---|---|
| RET-001 | Exact/FTS5 正确性与基准集 | 已有基础，待扩展 | PIPE-005 | 可重复数据集、Scope/lifecycle 负例和 Recall 基线 |
| RET-002 | 真实 Vector Retrieval 质量评测 | 待真实验收 | PIPE-006 | 真实 Ollama Embedding 与标注 Query 集评测 |
| RET-003 | RRF 融合质量评估 | 已实现，待评估 | RET-001/002 | 对比单路/多路 Recall、MRR、NDCG |
| RET-004 | 具体 Reranker Provider | 部分实现 | RET-003 | 至少一个 Provider；错误、超时、候选完整性测试 |
| RET-005 | HNSW ANN 准入评估 | 原型存在，待评估 | RET-002 | Exact 对照；Recall@K、MRR、NDCG、P95、内存、构建时间达标 |
| RET-006 | Retrieval Trace/Debug | 部分实现/待审计 | RET-003 | 追踪 Route、候选、融合、重排和过滤原因，不记录正文 |
| RET-007 | Context Assembly 质量 | 基础实现，待评估 | RET-003/006 | Token Budget、去重、来源、截断、任务相关性可测 |
| RET-008 | Temporal/Multi-hop Retrieval | 部分实现/未完成 | RET-007 | 历史事实、有效时间、多跳证据独立评测 |
| RET-009 | 大规模性能基准 | 未验收 | RET-005 | 10k/50k/100k 报告，记录硬件、模型、数据和配置 |

指标至少包括 Recall@K、Precision@K、MRR、NDCG、P50/P95、Index Build Time、内存和 Context Token Efficiency。独立向量数据库不是首期强制目标，先评估 SQLite Vector 与 ANN。

## 4. P1/P2 — Memory Intelligence 与 Lifecycle

| ID | 任务 | 状态 | 依赖 | 验收条件 |
|---|---|---|---|---|
| MEM-001 | Extraction Quality Evaluation | 待建立/部分实现 | PIPE-003 | 标注集评估准确率、召回率、幻觉和遗漏 |
| MEM-002 | Classification/Type Evolution | 部分实现 | MEM-001 | 类型边界、未知类型和演进测试 |
| MEM-003 | Deduplication/False-Merge Evaluation | 部分实现 | MEM-001 | 同义重复可合并，近似但不同事实不误合并 |
| MEM-004 | Semantic Conflict Resolution | 部分实现 | MEM-001/003 | 冲突识别、证据保留和人工复核 |
| MEM-005 | Memory Versioning | 部分实现/待审计 | MEM-004 | 历史、前后版本、来源和回滚可追溯 |
| MEM-006 | Temporal Fact Management | 部分实现 | MEM-005 | 时间语义明确，当前事实正确解析 |
| MEM-007 | Reinforcement/Confidence Update | 未实现 | MEM-001/004 | 新证据更新置信度，不按重复次数简单累加 |
| MEM-008 | Decay/Expiration | 未实现 | MEM-006 | 检索降权与事实过期分离 |
| MEM-009 | Forgetting/Deletion Propagation | 部分实现/待审计 | MEM-005/INF-004 | 删除覆盖规范数据、FTS、Vector、缓存、关系和派生内容 |
| MEM-010 | Source Attribution/Evidence | 部分实现 | PIPE-005 | 来源可追溯，证据可信度与引用边界明确 |
| MEM-011 | Memory Quality Scoring | 未实现 | MEM-001/004/010 | 可解释质量维度和离线评测，不只依赖 LLM 自评 |

## 5. P2 — Consolidation 与 Knowledge Evolution

| ID | 任务 | 状态 | 依赖 | 验收条件 |
|---|---|---|---|---|
| CON-001 | Consolidation Planner | 部分实现/待审计 | MEM-003/004 | 生成可审查、可追溯计划 |
| CON-002 | Consolidation Executor | 部分实现/待审计 | CON-001 | 幂等、事务、失败恢复和人工审批 |
| CON-003 | Experience Extraction | 未完成 | CON-001 | 跨 Session 提取经验并保留来源 |
| CON-004 | Project Summary | 部分实现/待评估 | CON-003 | 来源一致且支持增量更新 |
| CON-005 | Decision History | 未实现 | MEM-005/006 | 决策、依据、替代方案和结果可追踪 |
| CON-006 | Knowledge Abstraction | 未实现 | CON-003/004 | 多证据抽象模式，保留证据链、防止过度概括 |
| CON-007 | Memory Network Optimization | 未实现 | CON-002/006 | 冗余关系可识别，优化可评测、可回滚 |
| CON-008 | Consolidation Lineage | 部分实现/待审计 | CON-002 | 派生结果可追踪输入与操作版本 |
| CON-009 | Update Proposal Workflow | 未实现 | CON-001/002 | 高风险更新先提案、审批后执行 |

## 6. P3 — Extensions 与知识表达

| ID | 任务 | 状态 | 依赖 | 验收条件 |
|---|---|---|---|---|
| EXT-001 | Extension Contract | 未实现 | Core API 稳定 | Capability、依赖、生命周期和错误契约明确 |
| EXT-002 | Static Extension Registry | 未实现 | EXT-001 | 显式注册、重复/缺失依赖校验；不做动态 Go Plugin |
| EXT-003 | Extension Migration Isolation | 未实现 | EXT-001 | 独立 Schema/Migration，禁用扩展不阻塞 Core |
| EXT-004 | Evidence Extension | 未实现/能力边界待审计 | EXT-001 | 管理证据、引用和可信度，不复制 Raw Session |
| EXT-005 | Versioning Extension | 未实现/能力边界待审计 | EXT-001 | 版本历史与 Core 当前态解耦 |
| EXT-006 | Notes/Wiki Extension | 未实现 | EXT-001/003 | Markdown、链接、Memory 引用和独立生命周期 |
| EXT-007 | Unified Knowledge Retrieval | 未实现 | EXT-006/RET-007 | Memory 与 Note Passage 统一返回类型和来源 |
| EXT-008 | Dreaming Extension | 未实现 | CON-001..008 | 后台整理建议可审查、暂停和回滚 |

## 7. P3 — Agent Ecosystem

| ID | 任务 | 状态 | 依赖 | 验收条件 |
|---|---|---|---|---|
| AGT-001 | Pi Adapter 生产验收 | 待真实验收 | PIPE-003 | 真实目录、增量、改写检测、断点续跑通过 |
| AGT-002 | Adapter Contract Conformance Suite | 部分实现/待审计 | AGT-001 | 新 Adapter 共用契约测试 |
| AGT-003 | Claude Code Adapter | 未实现 | AGT-002 | 只读解析、增量、来源指纹和 E2E |
| AGT-004 | Codex Adapter | 未实现 | AGT-002 | 同上 |
| AGT-005 | Cursor Adapter | 未实现 | AGT-002 | 同上 |
| AGT-006 | Agent Identity Registry | 部分实现/待审计 | AGT-002 | Agent 身份、来源和实例可区分 |
| AGT-007 | Scope Authorization | 部分实现/待审计 | AGT-006 | API/MCP/检索入口一致授权，默认拒绝 |
| AGT-008 | Multi-Agent Concurrency | 待验收 | AGT-006/007 | 并发写入、重复同步和锁竞争无数据损坏 |

## 8. P4 — Reliability / Security / Operations

| ID | 任务 | 状态 | 依赖 | 验收条件 |
|---|---|---|---|---|
| INF-001 | Backup/Restore | 待审计 | Schema 稳定 | 一致性备份、恢复演练、校验和版本说明 |
| INF-002 | Migration Failure Recovery | 部分实现/待审计 | INF-001 | 中断、重放、回滚/恢复策略测试 |
| INF-003 | Integrity Audit | 未实现 | Core Schema | 检查孤儿关系、索引漂移、来源/版本一致性 |
| INF-004 | Derived Index Rebuild/Repair | 部分实现 | RET-002/MEM-009 | FTS/Vector 可重建，删除数据不复活 |
| INF-005 | Worker Retry/Crash Recovery | 部分实现/待审计 | CON-002 | 租约、重试、幂等和关机语义明确 |
| INF-006 | Concurrency/Long-running Stress | 未验收 | AGT-008 | Race、锁竞争、长运行和恢复报告 |
| INF-007 | Observability | 部分实现/待审计 | PIPE-007 | 结构化日志、指标、Trace 和脱敏 |
| INF-008 | Embedding Model Migration | 未实现 | RET-002 | Namespace 隔离、重建、切换和回滚 |
| INF-009 | Sensitive Data Policy | 部分实现/待审计 | PIPE-002 | 过滤、日志脱敏和 Provider 发送边界测试 |
| INF-010 | Export/Data Portability | 未实现 | INF-001 | 导出规范记忆、来源引用和关系 |
| INF-011 | Local Data Protection | 待 ADR | ADR | 本地 DB、凭据、备份威胁模型和方案 |

## 9. P4 — Runtime / Productization

| ID | 任务 | 状态 | 依赖 | 验收条件 |
|---|---|---|---|---|
| RUN-001 | New Core HTTP Runtime Cutover | 部分实现/未完成 | PIPE-007/AGT-007 | HTTP API 全部走新 Core Application |
| RUN-002 | New Core MCP Runtime Cutover | 部分实现/未完成 | PIPE-007/AGT-007 | MCP 工具、权限、错误语义和客户端验收 |
| RUN-003 | Legacy Runtime Retirement | 未实现 | RUN-001/002 | 旧能力承接、客户端迁移、独立 Breaking Change 批准 |
| UX-001 | Memory Inspector | 部分实现/待审计 | Core API | 查看 Memory、来源、状态和版本 |
| UX-002 | Memory Explorer | 未实现 | Graph API | 浏览实体、关系和 Scope |
| UX-003 | Retrieval Debugger | 未实现 | RET-006 | 解释召回、过滤、融合和重排 |
| UX-004 | Configuration Diagnostics | 部分实现/待审计 | PIPE-007 | Gateway、模型、Embedding、DB、Adapter 诊断 |
| UX-005 | Installation/Upgrade | 未实现 | INF-001/002 | 安装、配置、升级和恢复流程 |
| UX-006 | Release/Changelog | 未完成 | RUN-003 | 稳定发布、变更记录和发布门槛 |

## 10. ADR — 待决策事项

| ADR | 主题 | 建议 |
|---|---|---|
| ADR-001 | Core/Extension 边界 | Core 稳定，Extension 独立 Schema 和生命周期 |
| ADR-002 | Structured Memory 与 Notes/Wiki | 双层知识模型，通过统一 Retrieval Port 协作 |
| ADR-003 | Evidence/Versioning 所有权 | 明确 Extension 边界，避免重复存储和双重事实源 |
| ADR-004 | Vector Namespace/模型升级 | 模型和维度隔离，派生索引可重建 |
| ADR-005 | HNSW 准入与恢复 | 先评测，达到阈值才设为默认 |
| ADR-006 | Worker 模型 | 首期本地 Worker，不引入外部队列 |
| ADR-007 | Agent Identity/Scope | 身份认证与可见范围分离，默认拒绝 |
| ADR-008 | Backup/Restore | 明确 WAL、一致性快照、扩展数据和恢复顺序 |
| ADR-009 | SQLite/Future Storage Adapter | 领域模型统一，首期不做 SaaS/多租户 |
| ADR-010 | Privacy/Deletion | Raw Session 不入库，删除传播至派生数据 |

## 11. 当前近期执行顺序

1. PIPE-001：修复 Extraction JSON Decoder；CI 通过后再安排真实 Sync。
2. PIPE-002：补齐 Schema 兼容和错误响应测试。
3. PIPE-003/004：真实 Pi Workspace Sync 与断点续跑。
4. PIPE-005：审计真实 Core Memory、Scope、Source 和幂等结果。
5. PIPE-006/007：Ollama Vector 初始化和完整 Bootstrap 验收。
6. RET-002/003：真实检索质量评估，再决定 HNSW 是否启用。

## 12. Backlog 治理

Backlog ID 表示可独立验收的交付结果，Stage 表示实施批次；一个 Stage 可以完成多个 ID，一个 ID 也可以跨多个 Stage，但必须在关闭时满足完整验收条件。每个 Stage 声明处理的 Backlog IDs；完成后更新状态、Commit、CI、测试证据和真实环境限制。已完成项保留历史；范围变化时标记 Superseded 并关联替代 ID。新增任务前先检查是否属于既有任务的验收补充。中英文版本同步更新。本文件是任务状态唯一权威来源。
