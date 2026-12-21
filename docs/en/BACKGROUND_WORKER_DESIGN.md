# Unified Background Worker Design (Complete Proposal)

- Date: 2026-12-20
- Status: **Proposal / not implemented**
- Goal: fill the entire "Background Plane" from the early design at once, instead of scattered patches.
- Basis: `03_Cognitive_Architecture.md` §6.2, `08_Memory_Lifecycle_And_Evolution.md`, `IMPLEMENTATION_GAPS_AUDIT.md`.

## 1. Background and positioning

| Plane | Content | Status |
|---|---|---|
| Online | retrieval / RRF / ranking / Context | implemented |
| **Background** | dedup, conflict, consolidation, index maintenance, decay, expiration, reinforcement | **nearly empty** (pure functions exist, no production callers) |
| Offline | evaluation / benchmark / regression | CLIs exist, no orchestration |

Real DB: 4,334 Memories / 0 Relations / 0 relation_created operations → the background plane never ran.

**Unified Worker = one process + one ticker + one persistent cursor + pluggable tasks**, covering the whole background plane.

## 2. Architecture

```
hippora-core (in-process, enabled by default)
   │
worker.Worker
   - ticker (Interval)
   - cursor (worker_cursor table)
   - tasks []Task
   │ per tick:
   ├── scan new memories (per item) -> DedupTask / ConflictTask /
   │                                  ConsolidationTask / LifecycleTask
   ├── global maintenance (per tick) -> IndexTask
   └── low-frequency (per N ticks) -> DecayTask / ExpireTask / ReinforceTask
   │
   └── outcomes -> dreaming.Store (Proposal) / PlanRepository (Plan)
                  -> approval -> ExecutePlan
```

## 3. Task interface (pluggable)

```go
type Task interface {
    Name() string
    ProcessNew(ctx context.Context, m domain.Memory, env Env) ([]Outcome, error)
}
type GlobalTask interface {
    Name() string
    Run(ctx context.Context, env Env) ([]Outcome, error)
}
type Env struct {
    Store ports.CoreStorage
    Memories *coreapp.MemoryService
    Consolidation *consolidationapp.Service
    PlanRepo consolidationports.PlanRepository
    Dreaming *dreaming.Store
    Embedder ports.VectorEmbedder
    Config Config
    Logger *slog.Logger
}
type Outcome struct {
    Kind OutcomeKind // proposal_created | plan_prepared | state_changed | index_rebuilt | noop
    TargetID string
    Detail string
}
```

Tasks do not write Core directly (except low-risk auto tasks); they return Outcomes / produce Proposals, and existing Service executes after approval.

## 4. Task details

### 4.1 DedupTask
- `memoryintel.EvaluateDedup(m, candidate)` on Matcher.FindSimilar candidates
- verdict=duplicate → dreaming Proposal (merge/prune), never auto-delete
- reuse `internal/memoryintel/dedup.go`

### 4.2 ConflictTask
- `memoryintel.DetectConflicts(memories, records)` → []Conflict
- each Conflict → Proposal via `BuildConflictRequest`, both sides' evidence preserved
- reuse `internal/memoryintel/conflict.go`

### 4.3 ConsolidationTask
- `Matcher.FindSimilar` → `Adjudicator` → `Service.Prepare` → immutable Plan
- low-risk (relate/refines/derived_from) + AutoExecute → ExecutePlan
- high-risk (merge/conflict/supersedes) → PlanRepository + Dreaming Proposal, approval required
- reuse existing components unchanged

### 4.4 LifecycleTask (gaps 2, 3)
- per item: candidate → active (or pending_review by policy)
- global low-frequency: valid_until expired → expired/superseded; importance decay
- direct state changes (low risk, automatic, operation ledger, idempotent)
- prerequisite: extend MemoryStatus

### 4.5 IndexTask
- scan `memory_vectors` where `memory_updated_at != memories.updated_at` → rebuild
- FTS: `AuditIntegrity` orphan/count drift → `RebuildFTS`
- reuse `vectorroute.Rebuild` / `sqlitecore.RebuildFTS`

### 4.6 ReinforceTask (gap 4) — access_count approach rejected (2026-12-21)

**Decision: no "retrieval hit -> access_count++ -> confidence reinforcement".** The `ReinforceTask`/`Reinforcer` interfaces stay but are disabled by default until an external, evidence-based Reinforcer exists.

**Research basis**: Mem0 OSS has no access_count (scoring = semantic+BM25+entity boost); Letta/LangMem have no memory-level access counter; Graphiti `episode_mentions` is a static corpus signal built at write time (`Episodic-MENTIONS->Entity` count), not a retrieval-hit count.
**Why rejected**: access counting feeds system output back into ranking (sort -> count -> sort) and is self-reinforcing; also no open-source precedent.

- If "importance reranking" is wanted later: prefer Graphiti-style static mention-count (we already have edges to count) or a cross-encoder, not access count.

### 4.7 Approval model

| Task | Output | Default |
|---|---|---|
| Dedup / Conflict / high-risk Consolidation | Proposal / Plan | approval required |
| low-risk Consolidation (AutoExecute=true) | Plan | automatic |
| Lifecycle / Index / Reinforce | state change / repair | automatic (low-frequency, idempotent, ledger) |

Approval entry: `cmd/hippora-review -approve <proposal-id>` style CLI/API.

## 5. Cursor and crash safety

```sql
CREATE TABLE worker_cursor (
  name TEXT PRIMARY KEY,
  cursor_value TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
```

- tick: read cursor → scan → execute → advance cursor **only after all Outcomes persisted**
- crash rescan: idempotent via Proposal ID hash / Plan ID / UNIQUE edges / MemoryService idempotency keys
- per-task cursors optional (isolate failures)

## 6. Scheduling and config

```yaml
background_worker:
  enabled: false
  interval: "1m"
  batch_size: 100
  tasks:
    dedup: { enabled: true, min_score: 0.9 }
    conflict: { enabled: true }
    consolidation: { enabled: true, auto_execute: false, min_confidence: 0.7 }
    lifecycle: { enabled: true, decay_enabled: true, expire_enabled: true }
    index: { enabled: true, stale_check: true }
    reinforce: { enabled: true, every_n_ticks: 10 }
  approval: { mode: "manual" }
```

- `internal/config/config.go`: BackgroundWorkerConfig
- Worker runs in-process in `hippora-core` (`background_worker.enabled: true` by default); no separate worker binary

## 7. Lifecycle state machine extension (prerequisite)

```go
MemoryCandidate = "candidate"
MemoryPendingReview = "pending_review"
MemoryActive = "active"
MemorySuperseded = "superseded"
MemoryArchived = "archived"
MemoryExpired = "expired"
MemoryDeleted = "deleted"
```

Expand `CanTransitionTo`; Create defaults to candidate → Worker promotes to active (or pending_review by policy). Hard prerequisite for LifecycleTask.

## 8. Files (mostly new)

| File | Role |
|---|---|
| `internal/consolidation/worker/worker.go` | main loop, cursor, dispatch |
| `internal/consolidation/worker/task.go` | interfaces |
| `internal/consolidation/worker/tasks/*.go` | six tasks |
| `internal/consolidation/worker/cursor.go` | cursor persistence |
| `internal/coreruntime/background_worker.go` | in-process worker, started with hippora-core |
| `cmd/hippora-review/main.go` | approval CLI |
| `internal/core/domain/memory.go` | extend MemoryStatus |
| `internal/config/config.go` | config |
| `internal/adapters/sqlitecore/migrate.go` | Migration 7: worker_cursor |
| docs backlog | new BG-WORKER task group |

## 9. Validation

1. Unit tests per task, cursor advance, idempotent rescan, proposal dedup
2. Integration: new Memory → Worker once → Proposal/state change → approval → Plan → edges/state
3. Real data: one `-once` pass over 4,334 memories, count proposals/edges/state changes/stale indexes
4. Regression: go test ./..., 25-case Recall@10, LoCoMo evidence recall

## 10. Landing order

1. MemoryStatus extension + Migration 7 (worker_cursor)
2. Worker skeleton + cursor + `-once`
3. Low-risk tasks: Index → Lifecycle → Reinforce
4. Proposal tasks: Dedup → Conflict → Consolidation
5. Approval CLI
6. Config + standalone process + daemon docs
7. Real-data validation + full evaluation + docs

## 11. Conclusion

The unified Background Worker is not "7 scattered features" but the **complete implementation of the early architecture's Background Plane**: one process, one cursor, pluggable tasks, high-risk via Proposal approval, low-risk automatic and idempotent. It fills the biggest gap outside the online plane and is necessary for Core to reach "cognitive architecture complete".
