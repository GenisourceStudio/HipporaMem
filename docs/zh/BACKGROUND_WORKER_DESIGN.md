# 统一 Background Worker 设计（完整方案）

- 日期：2026-12-20
- 状态：**Proposal / 未实现**
- 目标：一次性补齐早期设计中「后台平面（Background Plane）」全部未落地能力，替代零散补丁。
- 依据：`03_Cognitive_Architecture.md` §6.2、`08_Memory_Lifecycle_And_Evolution.md`、`IMPLEMENTATION_GAPS_AUDIT.md`。

---

## 1. 背景与定位

早期定义的三平面：

| 平面 | 内容 | 现状 |
|---|---|---|
| 在线平面 | 检索/RRF/排序/Context | 已实现 |
| **后台平面** | 去重、冲突、巩固、索引维护、衰减、过期、强化 | **几乎全空**（纯函数有、无生产调用）|
| 离线平面 | 评测/基准/回归 | 有 CLI，无编排 |

真实库证据：4334 Memory / 0 Relation / 0 relation_created operation → 后台平面从未运行。

**统一 Worker = 一个进程 + 一个 ticker + 一个持久化游标 + 一组可插拔任务**，覆盖整个后台平面。

## 2. 总体架构

```
                   ┌──────────────────────────────┐
                   │  hippora-core（内嵌，默认启动）│
                   │  （独立进程，daemon/cron）     │
                   └───────────────┬──────────────┘
                                   │
                   ┌───────────────▼──────────────┐
                   │  worker.Worker               │
                   │  - ticker (Interval)          │
                   │  - cursor (worker_cursor 表)  │
                   │  - tasks []Task               │
                   └───────────────┬──────────────┘
                                   │ 每 tick：
        ┌──────────────────────────┼──────────────────────────┐
        ▼                          ▼                          ▼
  ┌───────────┐             ┌───────────┐             ┌───────────┐
  │ 扫描新记忆 │             │ 全局维护   │             │ 低频任务   │
  │ (per item)│             │ (per tick)│             │ (per N tick)│
  └─────┬─────┘             └─────┬─────┘             └─────┬─────┘
        │                          │                          │
  ┌─────▼──────────────┐   ┌──────▼────────┐         ┌───────▼──────┐
  │ DedupTask          │   │ IndexTask     │         │ DecayTask    │
  │ ConflictTask       │   │ (stale vector │         │ ExpireTask   │
  │ ConsolidationTask  │   │  /FTS repair) │         │ ReinforceTask│
  │ LifecycleTask      │   └───────────────┘         └──────────────┘
  └─────┬──────────────┘
        │ 产出 Proposal / Plan
        ▼
  ┌──────────────────────────────────────────┐
  │ dreaming.Store (Proposal)                │
  │ consolidation.PlanRepository (Plan)      │
  │ → 人工/API 审批 → ExecutePlan             │
  └──────────────────────────────────────────┘
```

## 3. 任务接口（可插拔）

```go
// internal/consolidation/worker/task.go
package worker

type Task interface {
    Name() string
    // ProcessNew 处理一条「上次游标之后新增/更新」的 Memory
    ProcessNew(ctx context.Context, m domain.Memory, env Env) ([]Outcome, error)
}

type GlobalTask interface {
    Name() string
    // Run 每 tick 执行一次，不针对单条 Memory
    Run(ctx context.Context, env Env) ([]Outcome, error)
}

type Env struct {
    Store       ports.CoreStorage
    Memories    *coreapp.MemoryService
    Consolidation *consolidationapp.Service
    PlanRepo    consolidationports.PlanRepository
    Dreaming    *dreaming.Store
    Embedder    ports.VectorEmbedder   // 可选，用于语义去重/巩固
    Config      Config
    Logger      *slog.Logger
}

type Outcome struct {
    Kind      OutcomeKind   // proposal_created | plan_prepared | state_changed | index_rebuilt | noop
    TargetID  string
    Detail    string
}
```

**设计要点**：任务不直接写 Core（除低风险自动任务），而是返回 Outcome / 产出 Proposal，审批后由现有 Service 执行——与早期「人工审核边界」一致。

## 4. 各任务详细设计

### 4.1 DedupTask（缺口 1）

- 输入：新 Memory m
- 处理：用 `memoryintel.EvaluateDedup(m, candidate)` 对同 scope 的近似 Memory 打分
- 候选来源：`Matcher.FindSimilar`（复用，避免全表扫描）
- 产出：`verdict=duplicate` → dreaming Proposal（type: merge / prune），**不自动删除**
- 阈值：`min_score`（配置，默认 0.9）；`needs_review` 一律产出 Proposal
- 复用：`internal/memoryintel/dedup.go`（不改）

### 4.2 ConflictTask（缺口 1）

- 输入：新 Memory m + evidence records
- 处理：`memoryintel.DetectConflicts(memories, records)` → []Conflict
- 产出：每个 Conflict → Proposal（build via `BuildConflictRequest`），保留双方证据
- 复用：`internal/memoryintel/conflict.go`（不改）

### 4.3 ConsolidationTask（已发现的缺口）

- 输入：新 Memory m
- 处理：`Matcher.FindSimilar` → `Adjudicator.Adjudicate` → `Service.Prepare` → 不可变 Plan
- 分流：
  - 低风险（relate/refines/derived_from）且 `AutoExecute=true` → `ExecutePlan`
  - 高风险（merge/conflict/supersedes）→ 存 PlanRepository + Dreaming Proposal，审批后执行
- 复用：`consolidationapp.Service` / `coreretrieval.Matcher` / `llmadjudicator`（不改）

### 4.4 LifecycleTask（缺口 2、3）

- 输入：新 Memory m（ProcessNew）+ 全量扫描（GlobalTask 低频）
- 处理：
  - 新 Memory：candidate → active（默认自动，或按策略 pending_review）
  - 全局：valid_until 到期 → expired/superseded；importance 衰减 → 更新或标记
- 产出：直接状态变更（低风险，自动），记录 operation ledger（幂等键）
- 前置：**扩展 MemoryStatus**（candidate/pending_review/superseded/expired）+ Lifecycle Policy Engine（当前只有 3 状态，见审计缺口 2）
- 复用：`memoryintel/temporal.go` 的时间语义

### 4.5 IndexTask（缺口 5）

- GlobalTask，每 tick 扫描：
  - `memory_vectors` 中 `memory_updated_at != memories.updated_at` → stale → 重建该条向量
  - FTS：`AuditIntegrity` 检查 orphan/计数漂移 → 必要时 `RebuildFTS`
- 产出：直接修复（低风险）+ operation 记录
- 复用：`vectorroute.Rebuild`、`sqlitecore.RebuildFTS`

### 4.6 ReinforceTask（缺口 4）— access_count 方案已否决（2026-12-21）

**决定：不做「检索命中 → access_count++ → confidence 强化」。** 接口 `ReinforceTask` / `Reinforcer` 保留但默认禁用，等有外部证据型 Reinforcer 再接。

**调研依据**（按方案评审约定）：Mem0 OSS 无 access_count（scoring 只有 semantic+BM25+entity boost）；Letta / LangMem 无记忆级访问计数；Graphiti `episode_mentions` 是写入时建立的静态语料信号（`Episodic-MENTIONS->Entity` 计数），不是检索命中计数。
**否决理由**：访问计数把系统输出当输入（排序→计数→排序）会自我强化；同时没有开源先例可参照。

- 若未来要做「重要度重排」：优先考虑 Graphiti 的静态 mention-count（我们已有边可统计）或 cross-encoder，而不是访问计数。

### 4.7 Outcome 审批模型

| 任务 | 产出 | 默认执行 |
|---|---|---|
| Dedup / Conflict / Consolidation（高风险）| Proposal / Plan | 否，需审批 |
| Consolidation（低风险，AutoExecute=true）| Plan | 是 |
| Lifecycle / Index / Reinforce | 状态变更/修复 | 是（低频、幂等、记 ledger）|

审批入口：扩展现有 `hippora-core` API 或 `cmd/hippora-credentials` 风格的 CLI（如 `cmd/hippora-review -approve <proposal-id>`）。

## 5. 游标与崩溃安全

### 5.1 游标表

```sql
CREATE TABLE worker_cursor (
  name TEXT PRIMARY KEY,        -- 'background' 或每任务名
  cursor_value TEXT NOT NULL,   -- 如 'memories.updated_at|id' 复合游标
  updated_at TEXT NOT NULL
);
```

### 5.2 推进规则

- 一次 tick：读游标 → 扫描 → 执行任务 → **只在所有 Outcome 持久化后**推进游标
- 崩溃重扫：重复处理同一批 Memory 不产生重复 Proposal/Plan/边（幂等键 + UNIQUE 约束）
- 每任务可独立游标（隔离子任务失败不影响其他任务）

### 5.3 幂等

- Proposal ID：`hash(task_name + target_id + input_fingerprint)`
- Plan ID：现有稳定派生（idempotency key）
- 边：UNIQUE(source, target, type)
- 状态变更：复用 MemoryService 的幂等键

## 6. 调度与配置

```yaml
background_worker:
  enabled: false                 # 默认关闭
  interval: "1m"
  batch_size: 100
  scan_order_by: "updated_at"    # 复合游标 (updated_at, id)
  tasks:
    dedup: { enabled: true, min_score: 0.9 }
    conflict: { enabled: true }
    consolidation: { enabled: true, auto_execute: false, min_confidence: 0.7 }
    lifecycle: { enabled: true, decay_enabled: true, expire_enabled: true }
    index: { enabled: true, stale_check: true }
    reinforce: { enabled: true, every_n_ticks: 10 }
  approval:
    mode: "manual"               # manual | auto-low-risk
```

- `internal/config/config.go` 增加 `BackgroundWorkerConfig`
- worker 默认内嵌在 `hippora-core` 进程（`background_worker.enabled: true`），随服务启动自动运行；无独立 worker 命令
- 提供 `-once` 模式（单次 tick，便于测试/cron）

## 7. 生命周期状态机扩展（前置）

当前 `MemoryStatus` 只有 active/archived/deleted。Worker 需要：

```go
MemoryCandidate     = "candidate"
MemoryPendingReview = "pending_review"
MemoryActive        = "active"
MemorySuperseded    = "superseded"
MemoryArchived      = "archived"
MemoryExpired       = "expired"
MemoryDeleted       = "deleted"
```

`CanTransitionTo` 扩展对应规则；Create 默认 candidate → Worker Promote 到 active（或按策略 pending_review）。

> 这是 Worker 的硬前置——没有状态扩展，LifecycleTask 无法工作。

## 8. 涉及文件（新增为主）

| 文件 | 职责 |
|---|---|
| `internal/consolidation/worker/worker.go` | Worker 主循环、游标、任务分发 |
| `internal/consolidation/worker/task.go` | Task / GlobalTask / Env / Outcome 接口 |
| `internal/consolidation/worker/tasks/dedup.go` | 去重任务 |
| `internal/consolidation/worker/tasks/conflict.go` | 冲突任务 |
| `internal/consolidation/worker/tasks/consolidation.go` | 巩固任务 |
| `internal/consolidation/worker/tasks/lifecycle.go` | 生命周期任务 |
| `internal/consolidation/worker/tasks/index.go` | 索引维护任务 |
| `internal/consolidation/worker/tasks/reinforce.go` | 强化任务 |
| `internal/consolidation/worker/cursor.go` | worker_cursor 持久化 |
| `internal/coreruntime/background_worker.go` | 内嵌 worker 装配（默认随 hippora-core 启动）|
| `cmd/hippora-review/main.go` | Proposal/Plan 审批 CLI |
| `internal/core/domain/memory.go` | 扩展 MemoryStatus（前置）|
| `internal/config/config.go` | BackgroundWorkerConfig |
| `internal/adapters/sqlitecore/migrate.go` | Migration 7: worker_cursor 表 |
| `docs/*/17_Master_Implementation_Backlog.md` | 新任务组 BG-WORKER |

## 9. 验证计划

1. **单测**：每任务独立测试（纯函数用 fake，状态变更用临时 DB）、游标推进、幂等重扫、Proposal 去重
2. **集成**：新 Memory → Worker once → 各类 Proposal/状态变更 → 审批 → Plan 执行 → 边/状态验证
3. **真实数据**：4334 条跑一次 `-once`，观测产出多少 Proposal/强边/状态变更/stale 索引
4. **回归**：`go test ./...`、25 条标注 Recall@10、LoCoMo evidence recall（TopK=10/20）

## 10. 落地顺序

1. MemoryStatus 扩展 + Migration 7（worker_cursor）
2. Worker 骨架 + 游标 + `-once` 模式
3. 低风险任务先接：IndexTask → LifecycleTask → ReinforceTask
4. 高风险任务接 Proposal：DedupTask → ConflictTask → ConsolidationTask
5. 审批 CLI（hippora-review）
6. 配置 + 独立进程 + daemon 文档
7. 真实数据验证 + 全量评测 + 文档更新

## 11. 结论

统一 Background Worker 不是"7 个零散功能"，而是早期架构里**后台平面的完整实现**：一个进程、一个游标、一组可插拔任务，把去重/冲突/巩固/生命周期/索引/强化统一编排，高风险走 Proposal 审批、低风险自动幂等执行。它补齐了在线平面之外最大的实现缺口，是 Core 达到"认知架构完整"的必要组件。
