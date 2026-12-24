# Implementation Gaps Audit: Capabilities Designed but Not Wired

- Date: 2026-12-20
- Method: compare `03_Cognitive_Architecture.md` execution planes (online/background/offline), `08_Memory_Lifecycle_And_Evolution.md` lifecycle state machine, and `15_Breaking_Refactor_Architecture.md` non-goals against actual code.
- Conclusion: besides the already-found missing Consolidation trigger layer, there are **6 more** similar gaps.

## Criteria

A capability counts as "implemented" only if: ① code exists; ② it is **called by a production path** (not just eval/tests); ③ it changes data or state. Pure functions in `internal/*intel*/` with no callers count as **not implemented**.

## Confirmed gaps

### Gap 1: Semantic dedup / conflict analysis (background plane) — pure functions only, no production callers

**Design intent** (`03` 6.2): semantic dedup, conflict analysis.

**State**:
- `internal/memoryintel/dedup.go` — `EvaluateDedup` (exists, pure function)
- `internal/memoryquality/dedup_eval.go` — eval wrapper (exists)
- `internal/memoryintel/conflict.go` — `DetectConflicts` (exists, pure function)
- **Production callers**: none (grep finds only tests and the packages themselves)

**Consequence**: new Memories are created without dedup/conflict checks; conflicting facts coexist unmarked.

**Fix**: part of the background worker (merge with async Consolidation Worker) — scan new Memories, call dedup/conflict detection, produce proposals.

### Gap 2: Full lifecycle state machine (doc 08) — only 3 states implemented

**Design intent** (`08` §3): `candidate → pending_review → active → superseded → archived → expired`.

**State** (`internal/core/domain/memory.go`): `MemoryActive / MemoryArchived / MemoryDeleted` only. No `candidate`, `pending_review`, `superseded`, `expired`; no Lifecycle Policy Engine (grep finds none).

**Consequence**: new Memories go straight to active; no candidate/review stage; expired facts only filtered by valid_until at query time; supersede relations exist but the source Memory's status never changes.

**Fix**: extend MemoryStatus + state machine + lifecycle policy engine (with Worker).

### Gap 3: Decay / expiration cleanup (background plane) — query-time decay only, no background cleanup

**Design intent** (`03` 6.2 + `08` §6/7): background importance decay, expiration marking.

**State**: MEM-008 `RecencyHalfLifeDays` is a **query-time score multiplier** (no storage change); `valid_from/until` is query-time AsOf filtering. No background decay/archive/cleanup (grep finds none in core application).

**Consequence**: 4,334 memories' importance never decays, expired memories never archived; DB grows only.

**Fix**: background worker periodically applies decay/expiration policies (reuse memoryintel temporal semantics).

### Gap 4: Reinforcement (doc 08 §5) — confidence pure function only, no wiring

**Design intent**: memories strengthen when repeatedly referenced.

**State**: `internal/memoryconfidence/update.go` (evidence-ID dedup confidence update) exists as pure function/tests; no production callers. `access_count`/`last_accessed_at` fields exist but only recorded, not used for confidence.

**Consequence**: frequently retrieved memories never get stronger; MEM-007 capability idle.

**Fix**: async access_count → confidence update after retrieval (careful about write amplification).

### Gap 5: Index maintenance automation (background plane) — tools exist, no scheduling

**Design intent** (`03` 6.2): index maintenance is a background task.

**State**: `cmd/core-fts-repair`, `core-vector-rebuild`, `orchestrator.RebuildVectorIndex` exist; **no automatic scheduling** — all manual.

**Consequence**: stale vectors (updated_at changed but vector not rebuilt) only found manually; HNSW graph not rebuilt.

**Fix**: background worker periodically scans stale vectors and rebuilds.

### Gap 6: Offline plane (03 6.3) — CLIs exist, no orchestration

**Design intent**: benchmarks, datasets, prompt/model comparison, regression.

**State**: CLIs complete (`eval-*`, `core-memory-quality`, `core-integrity-audit`); no unified entry to run the full suite and track trends (`eval-registry` exists but still manual).

**Consequence**: no one-click regression, no automatic quality regression detection.

**Fix**: `cmd/eval-suite` orchestrating all evaluations + registry tracking (low priority, does not affect production).

## Design boundaries (not gaps, but confirm)

| Item | Status | Note |
|---|---|---|
| Dynamic plugin loading | non-goal | explicitly out of scope |
| SaaS / multi-tenancy | non-goal | user decided future work; v1 design covers, v2 deferred |
| Database migration | non-goal | user decided future work |
| LLM inside Core | non-goal | Core stays provider-neutral; correct |

## Relation to Core v2 design

Of these 6 gaps, **1, 2, 3, 4, 5 should all be merged into the "unified Background Worker"** — the early design's "background plane" is one concept:

```
Background Worker (unified)
  ├── dedup / conflict analysis (gap 1) -> proposals
  ├── lifecycle state advance (gap 2): candidate -> active -> superseded/expired
  ├── decay / expiration (gap 3)
  ├── reinforcement (gap 4): access_count -> confidence
  ├── index maintenance (gap 5): stale vector/FTS detection & rebuild
  └── consolidation (already found): Matcher -> Adjudicator -> Plan -> edges
```

**This is not several scattered features but one unified background plane** — early architecture called it Background Plane. Only the online plane (retrieval/write) was implemented; the background plane is nearly empty.

## Recommendation

Extend the v2 "async Consolidation Worker" into a **unified Background Worker** covering gaps 1-5 (gap 6 offline eval separately). This:
- fixes all "designed but unwired" capabilities at once
- aligns with the early cognitive architecture (online/background/offline planes)
- makes edges, lifecycle states, index freshness, and confidence gradually correct as the worker runs

## Landing order (revised)

1. RelationBuilder + backfill (fix 0 edges first)
2. Background Worker skeleton: scan cursor + task dispatch (single ticker)
3. Consolidation task -> strong edges
4. Dedup/conflict task -> proposals
5. Lifecycle task: state advance + decay + expiration
6. Index maintenance: stale vector/FTS detection & rebuild
7. Reinforcement task (low frequency, avoid write amplification)
8. Offline eval orchestration (eval-suite)
9. Docs update + full evaluation

## Conclusion

Besides the missing Consolidation trigger layer, there are **5 more production-unwired capabilities** (dedup/conflict, lifecycle states, decay/expiration, reinforcement, index auto-maintenance), all belonging to the early design's "background plane". The right approach is not patching each individually but implementing one unified Background Worker to fill the entire background plane.
