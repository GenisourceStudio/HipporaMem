# Core Redesign v2: Dual-Layer Storage + Edge Building (No Tenant Dimension)

- Date: 2026-12-20
- Status: **Proposal / not implemented**
- Change from v1: **remove tenants / principals / tenant_id**; focus on Core essentials (dual-layer storage + edge building + recall); SaaS multi-tenancy deferred.
- Principle: no regard for effort, no compromises — optimal Core design.

## 1. Real-data status (why this must change)

```
memories: 4334
relations: 0
Memories with no relation: 4334 (100%)
```

- Relations are created **only by Consolidation** (merge/relate), which never ran on the real DB → 0 edges.
- Graph expansion (after `recallAndFuse`) is effectively a no-op on real data.
- This directly hurts multi_hop (evidence recall 0.319 @ TopK=10) and open_domain (0.255).

## 2. Target architecture (no tenant)

```
Layer 1: Raw Record Store (new)
  raw_records(id, agent_id, session_id, source_uri, record_id, ordinal,
              occurred_at, payload(raw text), content_hash, fingerprint, ingested_at)
  UNIQUE(agent_id, session_id, record_id)

Layer 2: Structured Fact (existing memories, extended with source_record_id)
  memories(id, ..., source_record_id FK → raw_records.id)

Layer 3: Relation Graph (new, automatic building)
  memory_relations(id, from, to, type, weight, metadata, created_at)
  — semantic types (Consolidation): supports/contradicts/supersedes/refines/duplicates/derived_from/related_to
  — Mnemon-style dimension types (RelationBuilder auto): temporal/entity/semantic/causal/narrative
  — automatic edges at write time + backfill for existing data

Layer 4: Derived (existing)
  memory_vectors / memory_fts / memory_operations / extensions
```

**Core principles**:
- Raw Record is the source of truth (raw turn text stored);
- Memory is an extracted structured fact linked by `source_record_id`;
- Relation is a semantic connection between Memories, **built automatically**, rebuildable;
- All derived indexes (FTS/vector/relations) rebuildable from canonical data.

## 3. Edge building: core design

### 3.1 Use existing relation types (no new types)

| Type | Semantics | Current source | After auto-building |
|---|---|---|---|
| `derived_from` | facts from same source | none | **auto**: shared source_record_id or source_ref prefix |
| `related_to` | weak association (legacy) | none | legacy only; new auto edges no longer written |
| `temporal` | temporal adjacency | none | **auto**: temporal adjacency (24h window) |
| `entity` | entity co-occurrence | none | **auto**: shared entities |
| `semantic` | semantic similarity | none | **auto**: cosine >= 0.75 |
| `causal` | causal (cause→effect) | none | **auto**: causal keyword + token overlap >= 15% candidate (optional LLM judge) |
| `narrative` | narrative order (same-session event flow) | none | **auto**: previous event in same source_session_id (source_occurred_at order) |
| `supports` | support | Consolidation | kept + extensible |
| `contradicts` | contradiction | Consolidation | kept + extensible |
| `supersedes` | supersession | Consolidation | kept |
| `refines` | refinement | Consolidation | kept |
| `duplicates` | duplicate | Consolidation | kept |

### 3.2 Auto edge rules (at write time)

After each new Memory is written, `RelationBuilder` runs in the same transaction:

**Rule 1: same-source derived edge (derived_from)**
- Condition: new Memory shares `source_record_id` with existing Memory
- Weight: 0.9
- Count: unlimited (usually few)

**Rule 2: entity co-occurrence edge (entity)**
- Condition: `entities_json` intersects existing Memory
- Weight: `0.3 × (|intersection| / |new entities|)`
- Count: max 5 per shared entity (Mnemon-style budget)
- Direction: symmetric

**Rule 3: semantic similarity edge (semantic)**
- Condition: cosine ≥ 0.75 (configurable)
- Weight: `0.2 × cosine`
- Count: max 3 (top-k by cosine)
- Note: **never create `duplicates`** — high similarity ≠ duplicate (MEM-003 false-merge lesson)

**Rule 4: temporal adjacency edge (temporal)**
- Condition: same scope, occurred_at within 24h window
- Weight: `0.2 × 1/(1+hours_diff)`
- Count: max 10
- Purpose: traversal path for temporal queries

**Edge budget**: max 20 auto edges per new Memory (configurable), keep by descending weight; idempotent via UNIQUE constraint.

### 3.3 Component

```
internal/core/application/relation_builder.go
  type RelationBuilder struct { store ports.CoreStorage; embedder ports.VectorEmbedder (optional); config RelationBuilderConfig }
  func (b *RelationBuilder) BuildFor(ctx, newMemory) ([]domain.MemoryRelation, error)

internal/core/application/memory_service.go
  Create(): transaction writes Memory → RelationBuilder → Relations
```

### 3.4 Backfill tool

```
cmd/core-graph-rebuild
  -db <path> -model <embedding-model> -batch-size 100 -rules derived,entity,semantic,temporal
```
- Full scan of 4334 Memories; idempotent; can run selected rules (e.g. skip semantic to avoid embedding cost).

## 4. Dual-layer storage (write & recall)

### 4.1 Write pipeline
```
Adapter reads RawRecord → write raw_records (idempotent) → Normalize → SessionEvent
→ Domain Policy + LLM extraction → MemoryCandidate
→ MemoryService.Create (writes Memory + source_record_id + RelationBuilder) → vector index
```

### 4.2 Recall pipeline
```
query → fact path (existing RRF: FTS5 + vector + entity/tag/recency)
→ graph expansion (now with real edges)
→ raw evidence supplement (fetch raw snippet by source_record_id)
→ rerank → topK → Context
```

## 5. Schema change (Migration 6)

```sql
CREATE TABLE raw_records (
  id TEXT PRIMARY KEY, agent_id TEXT NOT NULL, session_id TEXT NOT NULL,
  source_uri TEXT NOT NULL, record_id TEXT NOT NULL, ordinal INTEGER NOT NULL,
  occurred_at TEXT, payload TEXT NOT NULL, payload_format TEXT NOT NULL,
  content_hash TEXT NOT NULL, source_fingerprint TEXT NOT NULL,
  ingested_at TEXT NOT NULL,
  UNIQUE(agent_id, session_id, record_id)
);
ALTER TABLE memories ADD COLUMN source_record_id TEXT;
CREATE INDEX idx_memories_source_record ON memories(source_record_id);
```

## 6. Docs to update

| Document | Change |
|---|---|
| `15_Breaking_Refactor_Architecture.md` | remove "Raw Session not stored" non-goal and invariant #3 |
| `16_ADR.md` / ADR-010 | "Raw Record stored + deletion propagation" |
| `06_Memory_Storage_Schema.md` | add raw_records table |
| `17_Master_Implementation_Backlog.md` | new task group CORE-RAW / CORE-GRAPH / RET-RAW |

## 6.5 Asynchronous Consolidation Worker (filling the design gap)

### Background: design intent vs implementation

Early design (08 lifecycle, 03 cognitive architecture, EXT-008 Dreaming) positioned Consolidation as an **asynchronous/background** capability; but Stage 5.4 explicitly listed "automatic triggering" as a non-goal:

```
- Do not automatically trigger Consolidation.
- Do not introduce cross-process task queues or distributed locks.
- Bootstrap only provides explicit PrepareConsolidation / ExecuteConsolidationPlan / Consolidate entry points.
- Pi Session ingestion does not automatically trigger Consolidation.
```

Result: the Consolidation application layer is complete, but the **trigger layer was never implemented** — Dreaming Extension only has proposal data structures (Proposal/Store), no worker runs it periodically. This is the design-level root cause of 0 edges in the 4,334-memory real DB.

### Positioning: complementary to RelationBuilder, not overlapping

| | RelationBuilder (section 3) | Async Consolidation Worker (this section) |
|---|---|---|
| Output | many weak edges (related_to/derived_from), graph connectivity | few strong edges (supports/contradicts/supersedes/derived_from), semantically precise |
| Trigger | synchronous at write time (per Memory) | background periodically (e.g. every minute / every N new Memories) |
| Decisions | pure rules, no LLM | LLM Adjudicator + optional human approval |
| Cost | low | high (LLM calls) |
| Role | basic graph connectivity | fact-level consolidation (merge/conflict/supersede/refine) |

### Design

```
internal/consolidation/worker/worker.go (new)
  type Worker struct {
      service *consolidationapp.Service
      store ports.CoreStorage
      dreaming *dreaming.Store            // optional: reviewable proposals
      config WorkerConfig
  }
  type WorkerConfig struct {
      Interval time.Duration
      BatchSize int
      AutoExecute bool                    // false=proposals only (default)
      MinConfidence float64
      CursorKey string
  }
  func (w *Worker) Run(ctx) error
  func (w *Worker) Start(ctx)
```

**Flow**:
1. Scan new/updated Memories by persistent cursor (grouped by scope)
2. For each candidate: `Matcher.FindSimilar` for a bounded match set
3. `Adjudicator` produces Decision (merge/relate/conflict/supersedes/refines/noop)
4. `Prepare` generates an immutable Plan (fingerprint, idempotency key)
5. Branch:
   - `AutoExecute=false` (default): write Proposal to Dreaming Store, execute after approval
   - `AutoExecute=true`: low-risk actions auto-execute; high-risk (merge/conflict/supersedes) still require approval
6. Advance cursor only after Plan is durably persisted (crash-safe via replay)

### Reuse of existing components

- `consolidationapp.Service.Prepare / ExecutePlan / ExecutePersistedPlan` — unchanged
- `coreretrieval.Matcher` / `llmadjudicator` — unchanged
- `dreaming.Store` — unchanged (proposal persistence only)
- `PlanRepository` — must be configured (crash recovery)
- Cursor persistence — reuse Checkpoint mechanism (or new `consolidation_cursor` table)

### Safety boundaries

- Matcher enforces scope; Executor re-validates
- Low-confidence Decisions rejected before Core writes (existing behavior)
- High-risk actions never auto-execute by default
- Cursor advances only after Plan persisted

### New files

| File | Role |
|---|---|
| `internal/consolidation/worker/worker.go` + test | scanning/scheduling/cursor |
| `internal/consolidation/worker/config.go` | config |
| `cmd/hippora-consolidation-worker/main.go` | standalone entry (daemon/cron) |
| `internal/config/config.go` | `ConsolidationWorkerConfig` |
| `internal/bootstrap/orchestrator.go` | optional dependency injection |

### Validation

1. Unit tests: cursor, idempotent rescan, proposal generation, approval→execute, low-confidence rejection
2. Integration: new Memory → Worker scan → Proposal → approval → edge write
3. Real data: run one pass over 4,334 memories, count strong edges produced
4. Regression: 25-case + LoCoMo evidence recall

### Landing order (relative to v2 main flow)

1. RelationBuilder + backfill (fix 0 edges first, fast win)
2. Worker single-scan mode (no scheduler, manual trigger for validation)
3. Worker ticker + persistent cursor
4. Approval wiring (Dreaming Store ↔ ExecutePlan)
5. Optional AutoExecute (only after evaluation proves safe)

## 7. Validation

1. Unit tests: four edge rules, budget, idempotency, no-duplicates guarantee.
2. Backfill: 4334 Memories → target ≥80% have ≥1 edge.
3. Evaluation: compare LoCoMo evidence recall (TopK=10/20) before/after, focus multi_hop / open_domain.
4. Regression: 25-case Recall@10 must not drop.

## 8. Landing order

1. Migration 6: raw_records + source_record_id.
2. Write pipeline: RawRecord stored + source_record_id.
3. RelationBuilder (four rules + budget).
4. cmd/core-graph-rebuild backfill.
5. Dual-layer recall: fact path + graph expansion (now effective) + raw evidence supplement.
6. Async Consolidation Worker (section 6.5): single-scan -> ticker + cursor -> approval wiring -> optional AutoExecute.
7. Docs update + full evaluation.

## 9. Conclusion

Without tenant dimension, the optimal Core design = **dual-layer storage (raw records + structured facts) + automatically built semantic relation graph + async Consolidation Worker**. Edges move from "occasionally produced by Consolidation" to "weak edges built by rules at write time + backfilled + strong edges produced periodically by a background worker", filling the never-implemented "async Consolidation" gap from the early design and making graph expansion effective for multi_hop / open_domain recall.
