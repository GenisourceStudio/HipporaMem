# HipporaMem — Master Implementation Backlog

**Status:** Master backlog baseline, maintained with PR #29  
**Scope:** Breaking Refactor for the single-machine open-source edition  
**Companion docs:** [Architecture](15_Breaking_Refactor_Architecture.md) · [Execution Plan](16_Breaking_Refactor_Execution_Plan.md)  
**Note:** This is the single source of truth for task status and acceptance tracking, not a claim that every item has been audited file-by-file. Status changes require code, tests, CI, or live-environment evidence on the current PR HEAD. Architecture boundaries are defined by the companion Breaking Refactor Architecture; near-term stage order is defined by the Execution Plan.

## 1. Status and Delivery Rules

- **Implemented:** code and automated verification exist; this does not automatically mean production acceptance.
- **Awaiting live acceptance:** implementation/synthetic tests exist, but a real provider, dataset, or runtime is not validated.
- **Partial:** foundational implementation exists, but capability, boundaries, or integration remain incomplete.
- **Not implemented:** target capability has not been delivered.
- **Needs audit:** inspect current HEAD, call paths, and tests; do not infer absence from an old roadmap.

Every task has a stable ID, dependencies, acceptance criteria, and evidence. Code, tests, and Chinese/English docs for each Stage ship in one commit. Passing CI is not live-data acceptance. Raw Agent Sessions are not persisted in Core; only Policy-selected event content may be sent to the configured LLM Provider. Never delete a user's Core DB/Checkpoint to work around an error.

## 2. P0 — Live Data Pipeline

| ID | Task | Status | Dependencies | Acceptance criteria |
|---|---|---|---|---|
| PIPE-001 | Fix Extraction JSON Decoder | Blocked/to fix | Extractor | Accept entity array/object forms; reject invalid structures; create no invalid Memory |
| PIPE-002 | Harden Extraction Schema and candidate validation | Partial | PIPE-001 | Tests for missing fields, wrong types, empty candidates, extra fields, truncated responses |
| PIPE-003 | Live Pi Workspace Sync | Awaiting live acceptance | PIPE-001/002 | Real sessions reach Core with correct Scope; source files remain read-only |
| PIPE-004 | Checkpoint resume | Awaiting live acceptance | PIPE-003 | No lost events, duplicates, or skipped unfinished records after interruption |
| PIPE-005 | Core data/provenance audit | Awaiting live acceptance | PIPE-003 | Verify counts, types, Scope, SourceRef, idempotency, and privacy |
| PIPE-006 | Ollama Vector initialization/rebuild | Awaiting live acceptance | PIPE-003/005 | Namespace/Digest, count, dimensions, and revisions match; rebuild recovers |
| PIPE-007 | Full Bootstrap E2E | Awaiting live acceptance | PIPE-003..006 | audit/status/sync/search passes with environment and limitations recorded |

**Current blocker:** the latest live Sync returned an object for candidates[].entities while the Go decoder expected []string. Do not retry Sync before the fix and CI pass. Preserve the existing Core DB and per-record Checkpoints.

## 3. P1 — Retrieval and Vector

| ID | Task | Status | Dependencies | Acceptance criteria |
|---|---|---|---|---|
| RET-001 | Exact/FTS5 correctness and benchmark set | Foundation exists; extend | PIPE-005 | Reproducible dataset, Scope/lifecycle negative cases, Recall baseline |
| RET-002 | Live Vector Retrieval evaluation | Awaiting live acceptance | PIPE-006 | Real Ollama embeddings and annotated query set |
| RET-003 | RRF fusion quality | Implemented; evaluation pending | RET-001/002 | Compare single/multi-route Recall, MRR, NDCG |
| RET-004 | Concrete Reranker Provider | Partial | RET-003 | At least one provider; error, timeout, candidate integrity tests |
| RET-005 | HNSW ANN admission evaluation | Prototype exists; evaluation pending | RET-002 | Exact baseline; meet Recall@K, MRR, NDCG, P95, memory, build-time thresholds |
| RET-006 | Retrieval Trace/Debug | Partial/needs audit | RET-003 | Trace routes, candidates, fusion, reranking, filters without logging content |
| RET-007 | Context Assembly quality | Foundation exists; evaluation pending | RET-003/006 | Test token budget, deduplication, provenance, truncation, task relevance |
| RET-008 | Temporal/Multi-hop Retrieval | Partial/incomplete | RET-007 | Dedicated evaluation for historical facts, valid time, multi-hop evidence |
| RET-009 | Large-scale performance benchmark | Not accepted | RET-005 | 10k/50k/100k reports with hardware, model, data, and config |

Metrics include Recall@K, Precision@K, MRR, NDCG, P50/P95, index build time, memory, and context-token efficiency. A dedicated vector DB is not a first-release requirement; evaluate SQLite Vector and ANN first.

## 4. P1/P2 — Memory Intelligence and Lifecycle

| ID | Task | Status | Dependencies | Acceptance criteria |
|---|---|---|---|---|
| MEM-001 | Extraction Quality Evaluation | To establish/partial | PIPE-003 | Labeled set for precision, recall, hallucination, omissions |
| MEM-002 | Classification/Type Evolution | Partial | MEM-001 | Type boundaries, unknown types, evolution tests |
| MEM-003 | Deduplication/False-Merge Evaluation | Partial | MEM-001 | Merge paraphrases without merging similar but distinct facts |
| MEM-004 | Semantic Conflict Resolution | Partial | MEM-001/003 | Detect conflicts, preserve evidence, support review |
| MEM-005 | Memory Versioning | Partial/needs audit | MEM-004 | Trace history, before/after versions, provenance, rollback |
| MEM-006 | Temporal Fact Management | Partial | MEM-005 | Explicit time semantics and correct current-fact resolution |
| MEM-007 | Reinforcement/Confidence Update | Not implemented | MEM-001/004 | Update confidence from evidence without naïve duplicate counting |
| MEM-008 | Decay/Expiration | Not implemented | MEM-006 | Separate retrieval decay from factual expiration |
| MEM-009 | Forgetting/Deletion Propagation | Partial/needs audit | MEM-005/INF-004 | Delete canonical data, FTS, Vector, caches, relations, derived content |
| MEM-010 | Source Attribution/Evidence | Partial | PIPE-005 | Traceable provenance and explicit evidence trust/reference boundaries |
| MEM-011 | Memory Quality Scoring | Not implemented | MEM-001/004/010 | Explainable dimensions and offline evaluation; not LLM self-rating alone |

## 5. P2 — Consolidation and Knowledge Evolution

| ID | Task | Status | Dependencies | Acceptance criteria |
|---|---|---|---|---|
| CON-001 | Consolidation Planner | Partial/needs audit | MEM-003/004 | Reviewable, traceable candidate plans |
| CON-002 | Consolidation Executor | Partial/needs audit | CON-001 | Idempotency, transactions, recovery, human approval |
| CON-003 | Experience Extraction | Incomplete | CON-001 | Extract experience across sessions with provenance |
| CON-004 | Project Summary | Partial/evaluation pending | CON-003 | Source-grounded summaries with incremental updates |
| CON-005 | Decision History | Not implemented | MEM-005/006 | Trace decisions, rationale, alternatives, outcomes |
| CON-006 | Knowledge Abstraction | Not implemented | CON-003/004 | Abstract patterns while preserving lineage and avoiding overgeneralization |
| CON-007 | Memory Network Optimization | Not implemented | CON-002/006 | Detect redundant relations; evaluate and roll back |
| CON-008 | Consolidation Lineage | Partial/needs audit | CON-002 | Trace derived results to inputs and operation version |
| CON-009 | Update Proposal Workflow | Not implemented | CON-001/002 | Propose high-risk changes for approval before execution |

## 6. P3 — Extensions and Knowledge Representation

| ID | Task | Status | Dependencies | Acceptance criteria |
|---|---|---|---|---|
| EXT-001 | Extension Contract | Not implemented | Stable Core API | Capability, dependency, lifecycle, error contracts |
| EXT-002 | Static Extension Registry | Not implemented | EXT-001 | Explicit registration and dependency validation; no dynamic Go Plugin |
| EXT-003 | Extension Migration Isolation | Not implemented | EXT-001 | Independent schema/migrations; disabled Extension does not block Core |
| EXT-004 | Evidence Extension | Not implemented/boundary needs audit | EXT-001 | Evidence, references, trust without copying Raw Sessions |
| EXT-005 | Versioning Extension | Not implemented/boundary needs audit | EXT-001 | Version history decoupled from Core current state |
| EXT-006 | Notes/Wiki Extension | Not implemented | EXT-001/003 | Markdown, links, Memory references, independent lifecycle |
| EXT-007 | Unified Knowledge Retrieval | Not implemented | EXT-006/RET-007 | Unified typed Memory and Note Passage results with provenance |
| EXT-008 | Dreaming Extension | Not implemented | CON-001..008 | Reviewable, pausable, reversible background maintenance |

## 7. P3 — Agent Ecosystem

| ID | Task | Status | Dependencies | Acceptance criteria |
|---|---|---|---|---|
| AGT-001 | Pi Adapter production acceptance | Awaiting live acceptance | PIPE-003 | Real directory, incremental reads, rewrite detection, resume |
| AGT-002 | Adapter Contract conformance suite | Partial/needs audit | AGT-001 | Shared contract tests for new Adapters |
| AGT-003 | Claude Code Adapter | Not implemented | AGT-002 | Read-only parsing, incremental sync, source fingerprint, E2E |
| AGT-004 | Codex Adapter | Not implemented | AGT-002 | Same acceptance |
| AGT-005 | Cursor Adapter | Not implemented | AGT-002 | Same acceptance |
| AGT-006 | Agent Identity Registry | Partial/needs audit | AGT-002 | Distinguish Agent identity, source, and instance |
| AGT-007 | Scope Authorization | Partial/needs audit | AGT-006 | Consistent authorization across API/MCP/retrieval; deny by default |
| AGT-008 | Multi-Agent Concurrency | Awaiting acceptance | AGT-006/007 | Concurrent writes, duplicate sync, lock contention do not corrupt data |

## 8. P4 — Reliability, Security, and Operations

| ID | Task | Status | Dependencies | Acceptance criteria |
|---|---|---|---|---|
| INF-001 | Backup/Restore | Needs audit | Schemas stable | Consistent backup, restore drill, checksum, version docs |
| INF-002 | Migration Failure Recovery | Partial/needs audit | INF-001 | Interruption, replay, rollback/recovery tests |
| INF-003 | Integrity Audit | Not implemented | Core schema | Detect orphan relations, index drift, provenance/version inconsistencies |
| INF-004 | Derived Index Rebuild/Repair | Partial | RET-002/MEM-009 | Rebuild FTS/Vector; deleted data never reappears |
| INF-005 | Worker Retry/Crash Recovery | Partial/needs audit | CON-002 | Explicit leases, retries, idempotency, shutdown semantics |
| INF-006 | Concurrency/Long-running Stress | Not accepted | AGT-008 | Race, lock contention, long-running, recovery report |
| INF-007 | Observability | Partial/needs audit | PIPE-007 | Structured logs, metrics, traces, default redaction |
| INF-008 | Embedding Model Migration | Not implemented | RET-002 | Namespace isolation, rebuild, cutover, rollback |
| INF-009 | Sensitive Data Policy | Partial/needs audit | PIPE-002 | Tested filtering, log redaction, provider-send boundaries |
| INF-010 | Export/Data Portability | Not implemented | INF-001 | Export canonical memories, provenance references, relations |
| INF-011 | Local Data Protection | ADR required | ADR | Threat model and plan for local DB, credentials, backups |

## 9. P4 — Runtime and Productization

| ID | Task | Status | Dependencies | Acceptance criteria |
|---|---|---|---|---|
| RUN-001 | New Core HTTP Runtime cutover | Partial/incomplete | PIPE-007/AGT-007 | All HTTP APIs use new Core Application |
| RUN-002 | New Core MCP Runtime cutover | Partial/incomplete | PIPE-007/AGT-007 | MCP tools, authorization, errors, clients accepted |
| RUN-003 | Legacy Runtime retirement | Not implemented | RUN-001/002 | Legacy capability replacement, client migration, separate Breaking Change approval |
| UX-001 | Memory Inspector | Partial/needs audit | Core API | Inspect memories, provenance, status, versions |
| UX-002 | Memory Explorer | Not implemented | Graph API | Browse entities, relations, scopes |
| UX-003 | Retrieval Debugger | Not implemented | RET-006 | Explain recall, filters, fusion, reranking |
| UX-004 | Configuration Diagnostics | Partial/needs audit | PIPE-007 | Diagnose Gateway, models, Embedding, DB, Adapters |
| UX-005 | Installation/Upgrade | Not implemented | INF-001/002 | Install, configuration, upgrade, recovery |
| UX-006 | Release/Changelog | Incomplete | RUN-003 | Stable release, changelog, release gates |

## 10. ADR — Decisions Required

| ADR | Topic | Recommendation |
|---|---|---|
| ADR-001 | Core/Extension boundary | Stable Core; independent Extension schema and lifecycle |
| ADR-002 | Structured Memory and Notes/Wiki | Two-layer knowledge model via unified Retrieval Port |
| ADR-003 | Evidence/Versioning ownership | Define boundaries without duplicate storage or competing sources of truth |
| ADR-004 | Vector namespaces/model upgrades | Isolate model and dimensions; derived indexes rebuildable |
| ADR-005 | HNSW admission/recovery | Benchmark first; default only after thresholds |
| ADR-006 | Worker model | Local workers first; no external queue |
| ADR-007 | Agent Identity/Scope | Separate authentication and visibility; deny by default |
| ADR-008 | Backup/Restore | Define WAL, consistent snapshots, extension data, restore order |
| ADR-009 | SQLite/Future Storage Adapter | Unified domain model; no first-release SaaS/multi-tenancy |
| ADR-010 | Privacy/Deletion | No Raw Session persistence; propagate deletion to derived data |

## 11. Immediate Execution Order

1. PIPE-001: fix Extraction JSON Decoder; retry live Sync only after CI passes.
2. PIPE-002: complete schema compatibility and invalid-response tests.
3. PIPE-003/004: live Pi Workspace Sync and checkpoint resume.
4. PIPE-005: audit real Core Memory, Scope, Source, and idempotency.
5. PIPE-006/007: Ollama Vector initialization and full Bootstrap acceptance.
6. RET-002/003: evaluate live retrieval quality before deciding on HNSW.

## 12. Backlog Governance

A Backlog ID represents an independently acceptable outcome; a Stage is an implementation batch. One Stage may close multiple IDs, and one ID may span multiple Stages, but it closes only when all acceptance criteria are met. Each Stage declares its Backlog IDs. On completion, update status, commit, CI, test evidence, and live-environment limitations. Keep completed items as history; mark changed scope Superseded and link replacement IDs. Check existing IDs before adding tasks. Keep Chinese and English synchronized. This file is the single source of truth for task status.
