# Memory Consolidation — Stage 5.1 领域契约

**状态：** Stage 5.1 已实现为增量领域契约；尚未接入 Memory 写入链路。  
**范围：** Action / Decision / Plan / Target Snapshot / Matcher / Adjudicator。

## 1. 目标与边界

Memory Extraction 负责从 Session Event 中提取候选记忆；Memory Consolidation 负责判断候选与已有记忆之间的语义关系，并形成可审查的处理计划；Core 负责确定性地执行经过验证的变更。

本阶段只冻结跨模块契约和基本不变量，不执行任何 Memory 写入，不引入数据库表、后台任务、LLM SDK 或新检索算法。

依赖方向：

```text
Agent Event Processor
        |
        v
Consolidation Application (later stage)
        |
        +---- Matcher Port ------> Core Retrieval
        |
        +---- Adjudicator Port --> Rules / LLM Adapter
        |
        v
Consolidation Plan
        |
        v
Core Application (future execution boundary)
```

Consolidation 可以依赖 Core Domain 的候选与记忆模型；Core 不得反向依赖 Consolidation 或 LLM。

## 2. 六种 Action

| Action | 含义 | Stage 5.1 契约约束 |
|---|---|---|
| `create` | 没有合适的既有记忆，创建候选 | 不得携带目标或额外 Proposed |
| `update` | 更新一条既有记忆 | 必须恰好一个目标及 Proposed |
| `merge` | 将多条既有记忆整合为一条 | 至少两个目标及 Proposed |
| `relate` | 保留记忆内容，只建立关系 | 至少一个目标及 Relation Proposal |
| `noop` | 候选没有带来有效变化 | 不得携带变更目标或提案 |
| `conflict` | 候选与已有事实冲突，暂不覆盖 | 至少一个目标，不得携带变更提案 |

Stage 5.1 只定义合法结构，不决定自动执行阈值。后续阶段再通过策略定义自动执行、人工审核和拒绝条件。特别是 Merge 与 Conflict 不应在本阶段触发写操作。

## 3. 领域对象

### 3.1 Decision

`Decision` 表示 Adjudicator 对一个候选及其匹配结果的判断：

- `Action`：六种处理动作之一。
- `Targets`：决策所依据的既有 Memory 快照。
- `Proposed`：Update / Merge 的新候选内容。
- `Relations`：Relate 所需的关系提案。
- `Confidence`：限定在 [0, 1] 的判断置信度。
- `Rationale`：简短判断依据；不应写入完整私有 Session 内容。

### 3.2 TargetSnapshot

每个目标必须包含：

- Memory ID。
- 完整 Scope。
- 决策时读取到的 `UpdatedAt`。

执行阶段必须重新读取目标，并核对 Scope 和版本快照。目标已更新、归档、删除或 Scope 不匹配时，计划必须失效或重新 adjudicate，不得盲目覆盖。

当前 Core Memory 尚无独立递增 Revision 字段，因此 Stage 5.1 使用 `UpdatedAt` 作为乐观并发快照。后续若引入显式 Revision，应通过 ADR 替换此约定。

### 3.3 Plan

`Plan` 是不可变的提案封装，包含 Plan ID、Scope、原始 MemoryCandidate、Decision 和创建时间。

Plan 本身不是持久化任务，也不是 Core Operation；Stage 5.1 不为它增加数据库表。

## 4. Ports

### Matcher

`Matcher.FindSimilar` 接收候选、一个精确 Scope 和候选上限，返回可能相关的 Memory。

- 可以复用现有 Core Retrieval（FTS5 / Vector / RRF）。
- Matcher 只负责候选召回，不负责语义去重或最终授权。
- 不得扩大 Scope；返回结果仍需在应用层重新校验 Scope 和生命周期。
- 必须有明确的结果数量上限。

### Adjudicator

`Adjudicator.Adjudicate` 接收候选、Scope 和有界候选集，返回 provider-neutral 的 Decision。

- 可以由规则、LLM 或混合实现。
- Port 不暴露模型 SDK、Prompt 格式或供应商类型。
- 输出必须经过领域校验，不能直接成为 Core 写操作。

## 5. 不变量

1. 所有目标必须与候选属于完全相同的 Scope。
2. 所有目标必须携带非零 `UpdatedAt` 快照。
3. 目标 ID 不得重复。
4. Relation Proposal 只能指向已纳入版本快照的目标。
5. Confidence 和 Relation Weight 必须是有限数值且处于 [0, 1]。
6. Update 必须是单目标；Merge 必须至少两个目标。
7. Noop 不得携带写操作；Conflict 不得自动覆盖旧值。
8. Core 不依赖 Consolidation；LLM 不进入 Core Domain。
9. Stage 5.1 不修改 Agent Event Processor 现有写入流程。

## 6. 明确不在本阶段实现

- Retrieval Matcher 的具体适配器。
- LLM Adjudicator、Prompt 与结构化输出解析。
- Consolidation Planner / Application Service。
- 自动执行阈值和人工审核工作流。
- Merge / Update / Relation 的原子批量执行。
- Consolidation Operation Ledger、持久化任务或重试机制。
- Temporal validity、Evidence 实体和 Memory Version 表。

## 7. 验收标准

- 六种 Action 均有合法与非法结构测试。
- 跨 Scope、重复目标、缺失版本快照和未固定 Relation Target 均被拒绝。
- Plan 校验候选和 Decision。
- Consolidation Port 不依赖具体 LLM 或数据库实现。
- `go test ./internal/consolidation/...` 与全仓库测试通过。
- 现有 Agent → Core 写入行为保持不变。

## 8. 后续阶段

- **Stage 5.2 — Candidate Matching：** 将 Matcher 适配到 Core Retrieval，严格使用单一 Scope 和有限 TopK。
- **Stage 5.3 — LLM Adjudication：** 增加结构化输出、规则校验、置信度校准和 Prompt 版本。
- **Stage 5.4 — Safe Execution：** 在 Core 侧设计带 revision revalidation、幂等和原子性保证的执行边界。
- **Stage 5.5 — Evaluation：** 建立重复、补充、更新、合并、冲突分类评测集。

