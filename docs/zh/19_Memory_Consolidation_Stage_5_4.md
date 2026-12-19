# Memory Consolidation — Stage 5.4 Safe Execution

**状态：** 执行边界设计冻结；本文件不是执行器已实现的声明。  
**前置条件：** Stage 5.1 Domain Contract、Stage 5.2 Matcher、Stage 5.3 LLM Adjudicator。

## 1. 核心原则

LLM Decision 是不可信的建议，不是写入命令。只有 Core Application 可以执行 Memory 变更。执行器必须在同一个 Core Unit of Work 中完成目标复核、所有 canonical writes 和 Consolidation Operation Ledger 写入。

禁止在 Consolidation 层直接调用多个独立的 `MemoryService.Update` / `RelationService.Create` 来模拟原子事务。

## 2. 分层与依赖

```text
Matcher → Adjudicator → Decision → Plan
                               |
                               v
                  Consolidation Application
                               |
                    Core Consolidation Port
                               |
                               v
                  Core Application Service
                               |
                    Core Unit of Work
                    /       |       \
               Memories Relations Operations
```

- Consolidation Application 负责提交 Plan、执行策略和审核状态。
- Core Application 提供原子执行用例，接收 Core DTO；Core 不导入 Consolidation 包。
- Core Unit of Work 是唯一事务边界。
- SQLite 只是 Core Storage Adapter；不能把 SQL 事务逻辑写入 Consolidation。
- LLM Provider 不参与执行阶段。

## 3. 执行前校验（必须在事务内）

执行命令至少包含 Plan ID、Scope、Candidate、Decision、Idempotency Key。

在任何写操作之前，Core 必须：

1. 校验请求结构和 Candidate。
2. 检查 Idempotency Key：相同 Key + 相同 Fingerprint 返回原结果；不同 Fingerprint 返回冲突。
3. 重新读取 Decision 引用的全部目标 Memory。
4. 对每个目标精确比较 Memory ID、Scope、Active Status 和 UpdatedAt。
5. 任一目标不存在、已归档/删除、Scope 改变或 UpdatedAt 不一致，整个事务失败，返回明确的 stale-plan/conflict 错误。
6. 对关系端点再次验证 Scope 和生命周期。
7. 不允许调用方绕过上述校验直接传入更新后的 Memory 对象。

SQLite 当前使用 `BEGIN IMMEDIATE`，可以在事务开始后完成读取和写入，避免读后写升级竞争。其他 Storage Adapter 必须提供等价的原子并发保证。

## 4. 六种 Action 的执行语义

| Action | 执行语义 | 是否写入 |
|---|---|---|
| CREATE | 根据 Plan.Candidate 在指定 Scope 创建新 Memory | 是 |
| UPDATE | 将唯一目标更新为 Decision.Proposed 的完整内容 | 是 |
| MERGE | 明确指定一个 Survivor；将 Proposed 写入 Survivor，并归档其余目标 | 是 |
| RELATE | 创建 Plan.Candidate，并从新 Memory 向 Decision.Relations 指定目标创建关系 | 是 |
| NOOP | 返回无变更结果 | 否 |
| CONFLICT | 返回冲突结果，交由上层审核 | 否 |

### 4.1 必须补齐的 Decision 契约

当前 Decision 的 Merge 目标列表没有明确的 Survivor，不能依赖数组顺序猜测。因此执行前必须新增显式 `SurvivorID`，且该 ID 必须属于 Targets；非 MERGE Action 禁止设置该字段。LLM 输出必须提供 `survivor_id`，不得按数组顺序推断。

RELATE 的 Candidate 是新建 Memory；关系方向固定为新 Memory → 既有目标。关系的 TargetID 必须属于已校验的 Targets。模型不能指定任意 From ID。

UPDATE / MERGE 的 Proposed 必须是完整候选快照，不接受不明确的部分字段补丁。Core 应按明确字段映射构建 Memory，保留目标的 ID、Scope、CreatedAt 等系统字段。

### 4.2 Merge 的风险边界

- Survivor 必须显式指定，不得使用 LLM 返回数组的第一个元素作为隐式约定。
- 所有被归档目标与 Survivor 必须属于相同 Scope，且都通过 revision 校验。
- 归档和 Survivor 更新必须在同一事务中完成。
- 关系是否迁移、是否保留历史关系需要单独策略；Stage 5.4 默认不自动重写既有关系。
- 若目标关系存在唯一约束冲突，整个 Merge 事务回滚。

## 5. 幂等与 Operation Ledger

新增独立的 Consolidation Operation 类型，记录：

- Operation ID / Type。
- Plan ID（写入 fingerprint 或受控 metadata，不写入敏感原始 Session 内容）。
- Idempotency Key / Fingerprint。
- 结果 Memory ID（CREATE / RELATE 为新 Memory；UPDATE / MERGE 为 Survivor）。
- Applied 状态、摘要和时间。

同一个 Plan 的重放必须返回同一个结果，不得重复创建 Memory 或 Relation。相同 Key 对应不同请求必须返回 `ErrIdempotencyConflict`。

所有 Memory、Relation、Archive 和 Operation 记录必须处于同一事务。事务失败不得留下部分结果。

## 6. 向量索引与派生数据

Vector Index 不是 canonical source of truth。

- canonical transaction 成功提交后，才同步 Vector Index。
- 向量索引失败不能回滚已提交的 canonical transaction。
- 返回明确的“canonical commit succeeded, derived index sync failed”错误，并允许用相同幂等键重试修复。
- 重放幂等操作时也要允许触发派生索引修复。
- FTS5 继续由 SQLite canonical transaction 内的触发器维护。

## 7. 不可执行与人工审核

- NOOP：无写入，返回确定性结果。
- CONFLICT：不写入，返回冲突证据供后续审核。
- 低置信度、未审核、过期 Plan：默认不得执行。
- Stage 5.4 只提供执行入口的必要策略门禁，不实现完整审批 UI、队列或后台任务。
- 不允许把 LLM confidence 直接视为授权。执行策略必须独立于模型输出。

## 8. Stage 5.4 实施拆分

1. **5.4.1 Domain Contract**：增加显式 Merge Survivor、稳定 Plan Fingerprint 与对应测试。Plan ID 已由既有 `Plan.ID` 承担；Core stale-plan / idempotency 错误留在 Core Application 层定义。
2. **5.4.2 Core DTO / Port**：已定义不依赖 Consolidation Domain 的 Core 执行请求、结果、校验规则与 `ConsolidationExecutor` Port。
3. **5.4.3 Atomic Core Application**：在单一 Unit of Work 中实现 Create / Update / Merge / Relate。
4. **5.4.4 Idempotency**：扩展 Operation Type 和 ledger，覆盖同事务重放。
5. **5.4.5 Derived Index Repair**：提交后同步向量索引，支持重放修复。
6. **5.4.6 Tests**：覆盖 stale timestamp、scope mismatch、archived/deleted target、并发更新、事务中途失败、幂等重放、重复关系和向量同步失败。

## 9. 明确非目标

- 不改变 Agent → Core 现有写入链路。
- 不自动触发 Consolidation。
- 不实现完整人工审核产品。
- 不引入跨进程任务队列或分布式锁。
- 不自动迁移、重写或删除历史关系。
- 不将 LLM Prompt / Provider 依赖引入 Core。

## 10. Stage 5.4.1 已落地契约

- `Decision.SurvivorID` 仅允许用于 MERGE，且必须属于 `Decision.Targets`。
- LLM JSON 使用 `survivor_id` 显式返回 Survivor。
- `Plan.Fingerprint()` 使用 SHA-256，对 Target 与 Relation 顺序进行规范化，并排除 Plan ID / CreatedAt 等 envelope 元数据。

## 11. 验收标准

- Core 包不依赖 Consolidation 包。
- 执行前目标版本复核发生在同一事务中。
- 所有 canonical writes 与 operation ledger 原子提交。
- 任一校验或写入失败时无部分提交。
- 幂等重放不重复产生数据。
- stale plan 不得覆盖新版本 Memory。
- 向量索引失败可通过相同请求安全修复。
- CREATE / UPDATE / MERGE / RELATE 均有成功、失败、回滚和重放测试。
- NOOP / CONFLICT 不产生 Memory 写入。
- 现有 Agent 写入路径行为不变。


## 12. Stage 5.4.2 实施记录

Core 新增 `internal/core/domain/consolidation.go`，定义 Core 自有 Action、Target Snapshot、Relation Proposal、Request、Result DTO；请求校验覆盖 Scope、目标版本、重复目标、Survivor、关系端点与六种 Action 形态。新增 `internal/core/ports/consolidation.go` 作为唯一执行边界。该阶段只定义契约，不代表原子执行器已经实现。


## Stage 5.4.3 — Atomic Core Application

已实现 Core Application 的 `ConsolidationExecutor`，并通过 `ports.ConsolidationExecutor` 暴露能力。执行时在一个 Unit of Work 中重新读取并校验全部目标快照，再执行 canonical Memory / Relation 写入与 operation ledger 写入。

- CREATE：创建新 Memory。
- UPDATE：更新唯一目标。
- MERGE：显式 Survivor 接收 Proposed，其余目标归档；不自动重写历史关系。
- RELATE：创建新 Memory，并从新 Memory 指向已 pin 的目标创建关系。
- NOOP / CONFLICT：不写 canonical Memory / Relation。
- Stale revision、scope 变化、deleted / archived target 会使整个事务失败。
- Vector Index 仅在 canonical transaction commit 后同步；同步失败会明确返回“canonical 已提交、派生索引待修复”，可重建/修复流程与可靠 replay 留待 Stage 5.4.4。
- FTS5 仍由 SQLite canonical transaction 内的 triggers 维护。

说明：当前阶段的 operation ledger 已记录 CREATE / UPDATE / MERGE / RELATE / CONFLICT；纯 NOOP 没有可关联的 target，受现有 ledger schema 的 target_memory_id 必填约束，暂不写 ledger。完整幂等 replay / conflict 处理留在 Stage 5.4.4。


## Stage 5.4.4 — Idempotency & Replay

已实现 Consolidation 的幂等 Ledger 与结果重放：

- 在 Core Unit of Work 开始时，先按 Idempotency Key 查询 Ledger，再校验目标快照。已成功请求的重放不会因首次执行造成的 revision 变化而被误判为 stale。
- 同 Key + 同 Plan ID + 同 Fingerprint：返回 Ledger 保存的原始 Plan ID、结果状态、Result Memory ID 与提交时间，不重复写入 Memory / Relation。
- 同 Key 对应不同 Operation Type、Plan ID 或 Fingerprint：返回 ports.ErrIdempotencyConflict，不产生 canonical mutation。
- NOOP / CONFLICT 也写入 Ledger。其 target_memory_id 使用空值，result_object_id 使用 consolidation:none 哨兵，结果状态单独记录；不会伪造 Memory 目标。
- SQLite schema version 升级到 v3，新增 plan_id 与 result_status；保留既有 v1/v2 schema 演进路径。
- 对成功请求的重放，会重新读取本次请求触及的 Memory，并再次执行提交后的 Vector Index 同步；归档 Memory 从向量索引删除。这样向量同步失败后可以用原请求安全重试。

边界：本阶段提供同步重放修复，不引入后台任务队列、持久化重试调度或跨进程 worker。Vector Index 的最终一致性仍由调用方重放原请求或后续修复流程保证。


## Stage 5.4.5 — Derived Index Repair

已补齐 Consolidation 提交后的派生向量索引修复验证：

- Canonical Transaction 提交后才调用 MemoryVectorIndexer；索引失败不会回滚 Canonical Memory / Relation / Ledger。
- 原请求安全重放时，从 Ledger 读取原始结果并重新加载本次操作涉及的 Memory，再次同步向量索引。
- CREATE / UPDATE / MERGE / RELATE 涉及的结果与目标均纳入重放修复；MERGE 中已归档的重复 Memory 会执行 DeleteMemory。
- 新增故障注入测试：首次 IndexMemory 失败后，原请求重放可修复索引且不重复创建 Memory；首次归档向量删除失败后，重放可补做删除。
- SQLite Vector Index 已有条件写入（PutIfCurrent）与 revision guard，避免旧快照覆盖新版本；Vector Route 查询时也会复核 UpdatedAt、Scope 和 Lifecycle。

当前修复机制是同步、按原请求触发的 replay repair，不是独立后台队列。现有 Vector Route 的 Rebuild 支持稳定 ID 分页、批量处理和跳过当前版本；后续可将运维级重建入口纳入独立阶段。


## Stage 5.4.6 — Consolidation Application & Integration

已新增 `internal/consolidation/application.Service`，形成明确的应用层闭环：

```text
Candidate + Scope + Idempotency Key
                |
                v
      Core Retrieval Matcher
                |
                v
        LLM Adjudicator
                |
                v
      Validated Decision / Plan
                |
                v
      Core Consolidation Port
                |
                v
     Atomic SQLite Unit of Work
                |
                v
      Post-commit Vector Sync
```

- Application Service 串联 Matcher、Adjudicator 与 Core Consolidation Executor；Core 不依赖 Consolidation。
- 对 Matcher 返回值再次验证 Memory 结构、精确 Scope、Active Lifecycle 与重复 ID，避免将不可信检索结果直接交给模型。
- 低于独立配置阈值的 Decision 在进入 Core 前拒绝执行；LLM confidence 不构成授权。
- Plan ID 从 Idempotency Key 稳定派生。Application 拆分为 Prepare 与 ExecutePlan；调用方应在执行前持久化不可变 Plan。重试必须提交同一 Plan 与同一 Key，Fingerprint 校验执行语义，语义变化会触发 Core 幂等冲突。仅重新运行 Prepare / Consolidate 不能保证重建相同决策。
- Decision 转换为 Core-owned Request 后，只通过 ConsolidationExecutor 执行 canonical writes；向量同步仍在 Core commit 后进行。
- Bootstrap 提供显式 `PrepareConsolidation`、`ExecuteConsolidationPlan` 与一次性 `Consolidate` 入口，复用已配置的 Core Retrieval、LLM Client 和可选 Vector Index。需要崩溃后重试时，调用方应持久化 Plan 并调用 `ExecuteConsolidationPlan`；Pi Session ingestion 不会自动触发 Consolidation。
- LLM Provider Adapter 使用现有共享 LLM Client 的 `CompleteNoThinking`，不在 Core 或 Domain 中引入模型 SDK。
- 新增应用层单元测试，覆盖完整编排、低置信度拦截、跨 Scope 检索结果拒绝、同一不可变 Plan 重放、错误 Key 拒绝，以及 Matcher / Adjudicator / Executor 错误传播。
- 新增两层集成测试：其一使用真实 Core Retrieval Matcher + fake Adjudicator + 真实 SQLite Consolidation Executor；其二使用 synthetic Pi JSONL Session，贯通 Pi Adapter → Agent Runtime → Core Memory → Retrieval Matcher → fake Adjudicator → SQLite Consolidation Executor，验证 canonical Memory 更新。

验证边界：Pi 端到端测试使用 synthetic JSONL Session 与 fake Extractor / Adjudicator，不代表真实本地 Pi Session 或外部 LLM 服务已在线验证；Pi Session 原始数据不会被自动送入 Consolidation，测试通过显式调用应用层入口完成后半段。端到端自动化测试不需要真实 Ollama 或外部模型服务。


## Stage 5.5 — Consolidation Plan Lifecycle

已增加独立的 Plan Lifecycle 持久化边界：

- consolidation/domain.PlanRecord 将不可变 Plan 与生命周期元数据分离，状态为 Prepared、Applied、Rejected、Stale。
- consolidation/ports.PlanRepository 定义保存、读取和基于 expected status 的原子状态迁移；Domain 与 Application 不依赖 SQLite。
- 新增 internal/consolidation/adapters/sqliteplan，将 Plan JSON 与状态存入同一 SQLite 文件的独立 consolidation_plans 表。该 Adapter 只管理 Plan，不写 canonical Memory，也不取代 Core Operation Ledger。
- Bootstrap 在单机版本中自动装配 SQLite Plan Repository。Prepare 首先按稳定 Plan ID 查找已有记录；同一 Idempotency Key 的重试会复用原 Plan，不会再次调用 Matcher / LLM，也不会重建不同决策。
- ExecutePlan 在执行前读取持久化 Plan，并比较 Fingerprint；只有 Prepared / Applied 状态可执行。Core 成功返回 Applied 或 NoChange 后，Plan 转为 Applied。
- Core 已提交但 Plan 状态更新失败时，接口明确提示使用同一 Plan 重放；Core Operation Ledger 负责幂等结果恢复，重放后再次完成生命周期同步。
- 提供读取 Plan、人工拒绝 Plan、显式标记 Stale 的应用入口。Rejected / Stale 是终态；状态迁移使用 compare-and-swap，避免并发重复审批或覆盖。
- 新增 SQLite Repository 重启持久化、Fingerprint 保持、状态 CAS、终态保护、拒绝原因校验和相同 Plan ID 不可覆盖测试。

**边界说明：** Core canonical transaction 与 Plan Lifecycle 状态更新目前是两个独立事务。崩溃发生在 Core commit 与 Plan 状态更新之间时，调用方必须重放同一 Plan / Key 来收敛状态；不声称两个表已实现跨 Adapter 原子事务。NeedsReview 的审批后续动作仍需独立的审批策略与新执行意图，本阶段不把模型冲突结果伪装成 Applied。


### Stage 5.5.2 — Human Approval & Execution Policy

在 Plan Lifecycle 上补充独立审批机制：

- PlanRecord 增加 ApprovedAt / ApprovedBy；审批不会改变 Prepared 状态，也不会自动执行 Plan。
- PlanRepository 增加一次性 Approve 操作；只有 Prepared 且尚未审批的 Plan 可审批，使用事务与状态检查防止重复审批。
- 新增 ExecutionPolicy Port：LLM confidence 负责质量阈值，ExecutionPolicy 负责执行授权，两者职责完全分离。
- 默认策略 AllowPreparedExecution 保持显式准备后可执行；RequireHumanApproval 要求 ApprovedAt / ApprovedBy 均存在。
- Bootstrap Config 增加 ConsolidationRequireApproval。启用后，Prepare 只创建 Prepared Plan，调用方必须先调用 ApproveConsolidationPlan，再调用 ExecuteConsolidationPlan。
- 新增审批只记录不执行、重复审批拒绝、审批元数据持久化，以及 RequireHumanApproval 门禁测试。

当前审批人为调用方提供的 actor 标识；身份认证与授权仍由上层应用负责，本阶段不实现审批 UI、用户目录或权限系统。

- Core 在执行时发现目标 revision 已变化、Scope 不匹配或目标已归档/删除，会通过 Core Port 暴露稳定错误；Application 自动将对应 Prepared Plan 标记为 Stale，阻止后续重放覆盖新状态。
- RequireHumanApproval 对 Prepared Plan 强制审批；已经 Applied 的 Plan 允许幂等重放，以便修复 post-commit Vector Index，不会重复 canonical mutation。


### Stage 5.5.3 — Recovery Discovery & Observability

补齐 Plan 的运维查询、显式恢复与审计能力：

- SQLite 新增 append-only 表 consolidation_plan_events。Prepared 创建、人工审批、Applied / Rejected / Stale 状态迁移都会在同一 SQLite 事务中写入审计事件。
- 记录执行失败与恢复尝试事件；事件只保存 Plan ID、事件类型、Actor、Reason、时间戳，不复制 Candidate 或 Memory 内容。
- PlanRepository 新增按状态过滤的 List、Events、AppendEvent；PlanRecovery Port 单独提供 Prepared / Applied 待恢复任务发现。
- Bootstrap 新增 ListConsolidationPlans、ListRecoverableConsolidationPlans、GetConsolidationPlanEvents 和 ExecutePersistedConsolidationPlan。
- 增加 ExecutePersistedPlan(planID)：进程重启后不再需要原始调用方 Idempotency Key。Core Ledger 的幂等键统一使用不可变 Plan ID；外部 Idempotency Key 只用于确定 Plan ID，不需要以明文持久化。
- 恢复操作必须显式调用，不会在启动时自动执行。Prepared Plan 可按 ExecutionPolicy 决定是否执行；Applied Plan 可安全重放以修复 post-commit 派生索引。
- 新增测试覆盖按状态查询、recoverable 发现、Prepared / Approved / Applied / Rejected 审计顺序，以及不依赖原始调用方 Key 的持久化恢复。

**运维边界：** 当前提供的是恢复发现与显式恢复 API，不是后台 Worker、定时调度器或自动重试队列。审计事件是 append-only；执行失败事件记录尽力写入，不能替代外部日志/指标系统。
