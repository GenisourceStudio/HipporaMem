# Memory Consolidation — Stage 5.4 Safe Execution

**Status:** Stages 5.4.1–5.4.6 are implemented, including application orchestration, atomic Core execution, idempotent replay, and derived-index repair.  
**Prerequisites:** Stage 5.1 Domain Contract, Stage 5.2 Matcher, Stage 5.3 LLM Adjudicator.

## 1. Core Principle

An LLM Decision is untrusted advice, not a write command. Only the Core Application may execute Memory mutations. Target revalidation, canonical writes, and the Consolidation Operation Ledger must share one Core Unit of Work.

Do not simulate atomicity by calling multiple independent `MemoryService.Update` / `RelationService.Create` methods from Consolidation.

## 2. Layers and Dependencies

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

- Consolidation Application owns Plan submission, execution policy, and review state.
- Core Application exposes an atomic use case with Core DTOs; Core must not import Consolidation.
- Core Unit of Work is the only transaction boundary.
- SQLite remains a Core Storage Adapter; SQL transaction logic must not leak into Consolidation.
- LLM Providers are not involved during execution.

## 3. Pre-execution Validation (Inside the Transaction)

The command must include at least Plan ID, Scope, Candidate, Decision, and Idempotency Key.

Before any write, Core must:

1. Validate the request and candidate structure.
2. Check the idempotency key: same key + same fingerprint returns the original result; a different fingerprint returns a conflict.
3. Reload every Memory referenced by the Decision.
4. Compare each target's Memory ID, exact Scope, Active status, and UpdatedAt.
5. If any target is missing, archived/deleted, out of scope, or has a different UpdatedAt, fail the entire transaction with a clear stale-plan/conflict error.
6. Revalidate relation endpoints for Scope and lifecycle.
7. Never let callers bypass these checks by passing already-mutated Memory objects.

SQLite currently uses `BEGIN IMMEDIATE`, allowing reads and writes after the transaction begins and avoiding deferred read-to-write upgrade races. Other Storage Adapters must provide equivalent atomic concurrency guarantees.

## 4. Execution Semantics for All Six Actions

| Action | Execution semantics | Writes? |
|---|---|---|
| CREATE | Create a new Memory from Plan.Candidate in the requested Scope | Yes |
| UPDATE | Replace the single target with the complete Decision.Proposed content | Yes |
| MERGE | Update an explicitly designated Survivor with Proposed and archive the remaining targets | Yes |
| RELATE | Create Plan.Candidate and relations from the new Memory to the targets in Decision.Relations | Yes |
| NOOP | Return a no-change result | No |
| CONFLICT | Return a conflict result for later review | No |

### 4.1 Required Decision Contract Changes

The current Decision does not identify a Merge Survivor. Execution must not infer one from target array order. Add an explicit `SurvivorID`, require it to be one of the Targets, and reject it for every non-MERGE action. LLM output must provide `survivor_id`; never infer it from array order.

For RELATE, Candidate is a newly created Memory; relation direction is fixed as new Memory → existing target. Every relation TargetID must be among the validated Targets. The model cannot choose an arbitrary source ID.

UPDATE / MERGE Proposed must be a complete candidate snapshot, not an ambiguous partial patch. Core maps explicit fields while preserving system-owned target fields such as ID, Scope, and CreatedAt.

### 4.2 Merge Risk Boundaries

- Survivor must be explicit; never silently treat the first LLM-returned target as canonical.
- Survivor and every archived target must share the exact Scope and pass revision validation.
- Survivor update and secondary-target archival must commit in one transaction.
- Relation migration/retention requires a separate policy. Stage 5.4 does not rewrite existing relations by default.
- A uniqueness conflict on a relation must roll back the entire Merge transaction.

## 5. Idempotency and Operation Ledger

Add a dedicated Consolidation Operation type recording:

- Operation ID / Type.
- Plan ID (in fingerprint or controlled metadata; never raw sensitive Session content).
- Idempotency Key / Fingerprint.
- Result Memory ID (new Memory for CREATE / RELATE; Survivor for UPDATE / MERGE).
- Applied status, summary, and timestamp.

Replaying the same Plan must return the same result without creating duplicate Memories or Relations. Reusing a key for a different request must return `ErrIdempotencyConflict`.

All Memory, Relation, Archive, and Operation records must be in the same transaction. A failed transaction must leave no partial writes.

## 6. Vector Index and Derived Data

The Vector Index is not the canonical source of truth.

- Synchronize the Vector Index only after the canonical transaction commits.
- A vector indexing failure must not roll back the canonical transaction.
- Return a clear “canonical commit succeeded, derived index sync failed” error and allow repair by retrying with the same idempotency key.
- Idempotent replay must also be able to trigger derived-index repair.
- FTS5 remains maintained by triggers inside the SQLite canonical transaction.

## 7. Non-executable Outcomes and Human Review

- NOOP: no writes; return a deterministic result.
- CONFLICT: no writes; return conflict evidence for later review.
- Low-confidence, unreviewed, or stale Plans must not execute by default.
- Stage 5.4 adds only the necessary policy gate for the execution entry point; it does not implement a full approval UI, queue, or background worker.
- LLM confidence is not authorization. Execution policy must remain independent of model output.

## 8. Stage 5.4 Implementation Breakdown

1. **5.4.1 Domain Contract:** Add explicit Merge Survivor and a stable Plan Fingerprint with tests. Existing `Plan.ID` already provides the plan identifier; Core stale-plan / idempotency errors belong in the Core Application layer.
2. **5.4.2 Core DTO / Port:** Delivered Core-owned execution request/result DTOs, validation, and the `ConsolidationExecutor` Port without a Consolidation Domain dependency.
3. **5.4.3 Atomic Core Application:** Implement Create / Update / Merge / Relate in one Unit of Work.
4. **5.4.4 Idempotency:** Extend Operation Type and ledger for same-transaction replay.
5. **5.4.5 Derived Index Repair:** Sync vector index after commit and support replay repair.
6. **5.4.6 Tests:** Cover stale timestamps, scope mismatch, archived/deleted targets, concurrent updates, mid-transaction failures, idempotent replay, duplicate relations, and vector sync failures.

## 9. Explicit Non-goals

- No change to the current Agent → Core write path.
- No automatic Consolidation trigger.
- No full human-review product.
- No cross-process job queue or distributed lock.
- No automatic migration, rewriting, or deletion of historical relations.
- No LLM Prompt / Provider dependency in Core.

## 10. Stage 5.4.1 Contract Delivered

- `Decision.SurvivorID` is valid only for MERGE and must be one of `Decision.Targets`.
- LLM JSON explicitly returns `survivor_id`.
- `Plan.Fingerprint()` uses SHA-256, normalizes Target and Relation ordering, and excludes envelope metadata such as Plan ID / CreatedAt.

## 11. Acceptance Criteria

- Core packages do not depend on Consolidation packages.
- Target revision checks occur inside the same transaction.
- All canonical writes and the operation ledger commit atomically.
- Any validation or write failure leaves no partial commit.
- Idempotent replay does not duplicate data.
- A stale Plan can never overwrite a newer Memory revision.
- Vector-index failures can be repaired safely using the same request.
- CREATE / UPDATE / MERGE / RELATE have success, failure, rollback, and replay tests.
- NOOP / CONFLICT produce no Memory writes.
- The existing Agent write path remains unchanged.


## 12. Stage 5.4.2 Implementation Record

Core now defines its own Action, target snapshot, relation proposal, request, and result DTOs in `internal/core/domain/consolidation.go`. Request validation covers scope, revision snapshots, duplicate targets, Survivor selection, relation endpoints, and all six action shapes. `internal/core/ports/consolidation.go` defines the single execution boundary. This stage delivers contracts only; it does not claim that the atomic executor is implemented.


## Stage 5.4.3 — Atomic Core Application

The Core Application now implements `ConsolidationExecutor` through `ports.ConsolidationExecutor`. It re-reads and validates every pinned target inside one Unit of Work, then commits canonical Memory / Relation mutations and the operation ledger together.

- CREATE creates a new Memory.
- UPDATE replaces the single pinned target's proposed fields.
- MERGE applies Proposed to the explicit Survivor and archives the other targets; historical relations are not rewritten.
- RELATE creates a new Memory and relations from it to the pinned targets.
- NOOP / CONFLICT do not mutate canonical Memory / Relation records.
- Stale revisions, scope changes, and deleted / archived targets abort the whole transaction.
- Vector indexing runs only after canonical commit; failures explicitly report that canonical state committed while the derived index needs repair. Reliable replay / repair orchestration is deferred to Stage 5.4.4.
- FTS5 remains maintained by SQLite triggers inside the canonical transaction.

Note: the current ledger schema requires a target_memory_id. A pure NOOP has no target, so it does not append a ledger row in this stage. Full idempotent replay / conflict handling is deferred to Stage 5.4.4.


## Stage 5.4.4 — Idempotency & Replay

Consolidation idempotency and result replay are implemented:

- The executor checks the ledger by Idempotency Key at the beginning of the Core Unit of Work, before validating target snapshots. A replay therefore does not become stale merely because the first execution changed target revisions.
- Same key + same Plan ID + same Fingerprint returns the original Plan ID, result status, Result Memory ID, and commit timestamp from the ledger without repeating Memory / Relation writes.
- Reusing a key with a different Operation Type, Plan ID, or Fingerprint returns ports.ErrIdempotencyConflict without canonical mutations.
- NOOP / CONFLICT also append ledger records. Their target_memory_id is empty and result_object_id uses the consolidation:none sentinel; result status is stored separately, without inventing a Memory target.
- SQLite schema version is now v3, adding plan_id and result_status while preserving the existing v1/v2 schema evolution path.
- Replaying an applied request reloads every Memory touched by that request and retries post-commit Vector Index synchronization. Archived Memories are removed from the vector index. This allows a caller to safely retry the original request after a vector synchronization failure.

Boundary: this stage provides synchronous replay-based repair. It does not introduce a background queue, persistent retry scheduler, or cross-process worker. Vector Index eventual consistency remains the responsibility of replaying the original request or a later repair workflow.


## Stage 5.4.5 — Derived Index Repair

Post-commit derived vector-index repair is now covered for Consolidation:

- The MemoryVectorIndexer runs only after the Canonical Transaction commits. Index failures do not roll back canonical Memory / Relation / Ledger data.
- Replaying the original request reads the original result from the ledger, reloads the Memories touched by the request, and retries vector synchronization.
- The replay repair set includes result and target Memories touched by CREATE / UPDATE / MERGE / RELATE. Archived duplicate Memories in MERGE are sent to DeleteMemory.
- Failure-injection tests cover an initial IndexMemory failure followed by a successful replay without duplicate Memory creation, and an initial archived-vector deletion failure followed by replay repair.
- SQLite Vector Index already uses conditional writes (PutIfCurrent) and revision guards to prevent an older snapshot from overwriting a newer revision. Vector Route rechecks UpdatedAt, Scope, and lifecycle before returning results.

The repair mechanism is synchronous and triggered by replaying the original request; it is not a standalone background queue. The existing Vector Route Rebuild supports stable-ID pagination, bounded batches, and skipping current revisions. An operational rebuild entry point can be addressed in a separate stage.


## Stage 5.4.6 — Consolidation Application & Integration

A new `internal/consolidation/application.Service` completes the application-level flow:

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

- The Application Service coordinates Matcher, Adjudicator, and the Core Consolidation Executor; Core does not depend on Consolidation.
- Matcher results are revalidated for Memory structure, exact Scope, Active lifecycle, and duplicate IDs before being passed to the model.
- Decisions below an independently configured confidence threshold are rejected before reaching Core. LLM confidence is not authorization.
- Plan IDs are deterministically derived from the Idempotency Key. The Application separates Prepare from ExecutePlan; callers should persist the immutable Plan before execution. Retries must submit the exact same Plan and key. The fingerprint protects execution semantics and semantic changes produce a Core idempotency conflict. Re-running Prepare / Consolidate alone does not guarantee the same decision.
- Decisions are translated into Core-owned requests and applied only through the ConsolidationExecutor. Vector synchronization remains post-commit.
- Bootstrap exposes explicit `PrepareConsolidation`, `ExecuteConsolidationPlan`, and one-shot `Consolidate` entry points, reusing configured Core Retrieval, the shared LLM Client, and the optional Vector Index. For crash-safe retries, callers should persist the Plan and call `ExecuteConsolidationPlan`. Pi Session ingestion does not automatically trigger Consolidation.
- The LLM Provider Adapter uses the shared client's `CompleteNoThinking`; no model SDK is introduced into Core or Domain.
- Application unit tests cover orchestration, low-confidence gating, rejection of cross-scope retrieval results, replay of the same immutable Plan, rejection of a mismatched key, and error propagation from Matcher / Adjudicator / Executor.
- Two integration layers are covered: one uses the real Core Retrieval Matcher, a fake Adjudicator, and the real SQLite Consolidation Executor; the other uses a synthetic Pi JSONL Session and exercises Pi Adapter → Agent Runtime → Core Memory → Retrieval Matcher → fake Adjudicator → SQLite Consolidation Executor through canonical Memory update.

Validation boundary: the Pi end-to-end test uses a synthetic JSONL Session and fake Extractor / Adjudicator; it does not claim validation against a real local Pi Session or external LLM service. Pi Session ingestion does not automatically submit data to Consolidation; the latter half is invoked explicitly through the application API. Automated tests do not require a live Ollama or external model service.


## Stage 5.5 — Consolidation Plan Lifecycle

A dedicated Plan Lifecycle persistence boundary has been added:

- consolidation/domain.PlanRecord separates the immutable Plan from lifecycle metadata. Supported states are Prepared, Applied, Rejected, and Stale.
- consolidation/ports.PlanRepository defines save, load, and expected-state atomic transitions. Domain and Application do not depend on SQLite.
- A new internal/consolidation/adapters/sqliteplan adapter stores Plan JSON and lifecycle state in a dedicated consolidation_plans table in the same SQLite file. It manages Plans only; it does not write canonical Memories or replace the Core Operation Ledger.
- Bootstrap wires the SQLite Plan Repository for the single-machine edition. Prepare first looks up the stable Plan ID; retries with the same Idempotency Key reuse the original Plan without rerunning Matcher / LLM or rebuilding a different decision.
- ExecutePlan loads the persisted Plan and verifies its Fingerprint before execution. Only Prepared / Applied plans are executable. After Core returns Applied or NoChange, the Plan transitions to Applied.
- If Core has committed but the lifecycle update fails, the API explicitly instructs callers to replay the same Plan. The Core Operation Ledger restores the idempotent result, after which lifecycle synchronization can be retried.
- Application entry points now support loading a Plan, explicitly rejecting it, and marking it Stale. Rejected / Stale are terminal. Transitions use compare-and-swap to prevent concurrent duplicate approvals or overwrites.
- SQLite repository tests cover persistence across reopen, fingerprint stability, compare-and-swap, terminal-state protection, rejection-reason validation, and immutable Plan IDs.

**Boundary:** The Core canonical transaction and Plan Lifecycle update are currently separate transactions. If a crash occurs between Core commit and the Plan state update, callers must replay the same Plan / Key to converge the state; cross-adapter atomicity is not claimed. The post-review action for a NeedsReview result still requires a separate approval policy and execution intent. This stage does not misrepresent a model conflict as Applied.


### Stage 5.5.2 — Human Approval & Execution Policy

An explicit approval mechanism is layered onto Plan Lifecycle:

- PlanRecord now carries ApprovedAt / ApprovedBy. Approval does not change the Prepared state and never executes the Plan by itself.
- PlanRepository exposes a one-time Approve operation. Only a Prepared, not-yet-approved Plan can be approved; the operation uses a transaction and state checks to reject duplicate approvals.
- A separate ExecutionPolicy Port governs authorization. LLM confidence is a quality threshold; ExecutionPolicy is the execution authorization boundary. They are independent.
- AllowPreparedExecution preserves the default flow where a prepared Plan may execute. RequireHumanApproval requires both ApprovedAt and ApprovedBy.
- Bootstrap Config adds ConsolidationRequireApproval. When enabled, callers must invoke ApproveConsolidationPlan after PrepareConsolidation and before ExecuteConsolidationPlan.
- Tests cover approval without execution, duplicate-approval rejection, persisted approval metadata, and the RequireHumanApproval gate.

The approver actor is supplied by the caller. Authentication and authorization of that identity remain the responsibility of the hosting application; this stage does not implement an approval UI, user directory, or permission system.

- When Core detects a changed target revision, scope mismatch, or archived/deleted target, it returns stable errors through the Core Port. The Application automatically marks the corresponding Prepared Plan as Stale, preventing later replay from overwriting newer state.
- RequireHumanApproval gates Prepared plans. Already Applied plans remain replayable for post-commit Vector Index repair; Core idempotency prevents repeated canonical mutations.


### Stage 5.5.3 — Recovery Discovery & Observability

Plan operations now include listing, explicit recovery, and audit history:

- SQLite adds an append-only consolidation_plan_events table. Prepared creation, human approval, and Applied / Rejected / Stale transitions write audit events in the same SQLite transaction as their corresponding lifecycle mutation.
- Execution failures and recovery attempts are also recorded. Events contain only Plan ID, event type, Actor, Reason, and timestamp; Candidate or Memory content is not copied into the audit log.
- PlanRepository adds status-filtered List, Events, and AppendEvent methods. The separate PlanRecovery Port discovers Prepared / Applied plans that may need operator action.
- Bootstrap exposes ListConsolidationPlans, ListRecoverableConsolidationPlans, GetConsolidationPlanEvents, and ExecutePersistedConsolidationPlan.
- ExecutePersistedPlan(planID) resumes after process restart without the original caller Idempotency Key. The Core Ledger now uses the immutable Plan ID as its idempotency key; the external key is used only to derive the Plan ID and is not persisted in plaintext.
- Recovery is always explicit and never runs automatically at startup. Prepared plans remain subject to ExecutionPolicy; Applied plans may be replayed safely to repair post-commit derived indexes.
- Tests cover status-filtered listing, recoverable discovery, Prepared / Approved / Applied / Rejected audit ordering, and persisted recovery without the original caller key.

**Operational boundary:** This provides recovery discovery and explicit recovery APIs, not a background worker, scheduler, or automatic retry queue. Audit events are append-only. Execution-failure event writes are best-effort and do not replace external logging / metrics infrastructure.
