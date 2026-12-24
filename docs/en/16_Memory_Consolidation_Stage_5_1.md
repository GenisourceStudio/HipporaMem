# Memory Consolidation — Stage 5.1 Domain Contracts

**Status:** Stage 5.1 is implemented as additive domain contracts; it is not wired into the Memory write path.  
**Scope:** Action / Decision / Plan / Target Snapshot / Matcher / Adjudicator.

## 1. Goal and Boundaries

Memory Extraction turns Session Events into candidate memories. Memory Consolidation determines the semantic relationship between a candidate and existing memories, then produces a reviewable plan. Core is responsible for deterministic execution of validated changes.

This stage defines module contracts and invariants only. It performs no Memory writes and introduces no database tables, background jobs, LLM SDKs, or new retrieval algorithms.

Dependency direction:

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

Consolidation may depend on Core Domain candidate and memory models. Core must not depend on Consolidation or an LLM.

## 2. Six Actions

| Action | Meaning | Stage 5.1 contract |
|---|---|---|
| `create` | No suitable existing memory; create the candidate | No targets or separate Proposed payload |
| `update` | Update one existing memory | Exactly one target and a Proposed candidate |
| `merge` | Consolidate multiple memories into one | At least two targets and a Proposed candidate |
| `relate` | Preserve memory content and add relations | At least one target and Relation Proposals |
| `noop` | Candidate adds no meaningful change | No mutation targets or proposals |
| `conflict` | Candidate conflicts with existing facts; do not overwrite | At least one target and no mutation proposal |

Stage 5.1 defines valid structures, not automatic-execution thresholds. Later stages will define automatic execution, human review, and rejection policies. In particular, Merge and Conflict do not trigger writes in this stage.

## 3. Domain Objects

### 3.1 Decision

`Decision` captures the Adjudicator's judgment for one candidate and its match set:

- `Action`: one of the six dispositions.
- `Targets`: snapshots of existing memories considered by the decision.
- `Proposed`: replacement candidate content for Update / Merge.
- `Relations`: relation proposals for Relate.
- `Confidence`: finite confidence in [0, 1].
- `Rationale`: concise reasoning; it must not contain a full private Session transcript.

### 3.2 TargetSnapshot

Every target includes:

- Memory ID.
- Full Scope.
- The `UpdatedAt` value observed during adjudication.

The execution stage must reload each target and verify its Scope and revision snapshot. If a target has changed, been archived, deleted, or moved outside the expected Scope, the plan must be rejected or adjudicated again rather than blindly applied.

Core Memory currently has no dedicated monotonic Revision field, so Stage 5.1 uses `UpdatedAt` as an optimistic concurrency snapshot. If an explicit Revision is introduced later, an ADR must replace this convention.

### 3.3 Plan

`Plan` is an immutable proposal envelope containing a Plan ID, Scope, original MemoryCandidate, Decision, and creation time.

A Plan is not a persisted job or a Core Operation. Stage 5.1 adds no database table for it.

## 4. Ports

### Matcher

`Matcher.FindSimilar` accepts a candidate, one exact Scope, and a candidate limit, and returns potentially related memories.

- It may reuse existing Core Retrieval (FTS5 / Vector / RRF).
- Matcher generates candidates; it does not perform semantic deduplication or final authorization.
- It must not broaden Scope; the application layer must still revalidate Scope and lifecycle.
- The result count must be bounded.

### Adjudicator

`Adjudicator.Adjudicate` accepts a candidate, Scope, and bounded candidate set, and returns a provider-neutral Decision.

- It may be implemented with rules, an LLM, or a hybrid.
- The Port exposes no model SDK, Prompt format, or vendor-specific type.
- Its output must pass domain validation and cannot directly trigger a Core write.

## 5. Invariants

1. Every target must belong to exactly the same Scope as the candidate.
2. Every target must carry a non-zero `UpdatedAt` snapshot.
3. Target IDs must be unique.
4. A Relation Proposal may only point to a target with a pinned revision.
5. Confidence and Relation Weight must be finite and within [0, 1].
6. Update requires one target; Merge requires at least two.
7. Noop carries no mutation; Conflict must not automatically overwrite existing content.
8. Core does not depend on Consolidation; LLM code does not enter Core Domain.
9. Stage 5.1 does not modify the existing Agent Event Processor write flow.

## 6. Explicitly Out of Scope

- Concrete Retrieval Matcher adapter.
- LLM Adjudicator, Prompts, and structured-output parsing.
- Consolidation Planner / Application Service.
- Automatic thresholds and human-review workflow.
- Atomic batch execution of Merge / Update / Relation.
- Consolidation Operation Ledger, persisted jobs, or retry mechanisms.
- Temporal validity, Evidence entities, and Memory Version tables.

## 7. Acceptance Criteria

- Valid and invalid structures are tested for all six Actions.
- Cross-Scope targets, duplicate targets, missing revision snapshots, and unpinned relation targets are rejected.
- Plan validation checks both candidate and Decision.
- Consolidation Ports do not depend on a concrete LLM or database implementation.
- `go test ./internal/consolidation/...` and the full repository test suite pass.
- Existing Agent → Core write behavior remains unchanged.

## 8. Next Stages

- **Stage 5.2 — Candidate Matching:** adapt Matcher to Core Retrieval with one exact Scope and bounded TopK.
- **Stage 5.3 — LLM Adjudication:** add structured output, rule validation, confidence calibration, and Prompt versioning.
- **Stage 5.4 — Safe Execution:** design a Core-side execution boundary with revision revalidation, idempotency, and atomicity.
- **Stage 5.5 — Evaluation:** build datasets for duplicate, reinforcement, refinement, update, merge, and conflict classification.

