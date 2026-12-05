# Hippora — Architecture Decision Records (ADR)

**Document version:** v1.0  
**Document status:** Decision baseline draft  
**Purpose:** Record architectural choices, decision rationale, impact, and items pending validation

---

## 1. ADR Management Standards

ADRs (Architecture Decision Records) are used to record Hippora's important architectural decisions.

Each ADR must contain at least:

- Decision number.
- Decision title.
- Status.
- Background.
- Decision content.
- Alternatives.
- Decision rationale.
- Impact.
- Validation method.

### 1.1 ADR Status

| Status | Meaning |
|---|---|
| Proposed | Under proposal |
| Accepted | Accepted |
| Rejected | Rejected |
| Superseded | Superseded by a new decision |
| Deprecated | Deprecated |

### 1.2 Decision Levels

**Product strategy decisions:** determine product direction and boundaries.

**Architecture decisions:** determine modules, dependencies, and technical structure.

**Technology selection decisions:** determine specific technical implementations.

**Assumptions pending validation:** approaches not yet confirmed through experimentation.

---

## 2. ADR-001: Product positioned as a Cognitive Engine

**Status:** Accepted

### Background

Hippora initially revolved around AI Agent Memory, but the long-term product vision should not be limited to memory storage.

### Decision

Hippora is positioned as:

**A Cognitive Engine for AI Agents.**

English positioning:

AI Cognitive Infrastructure for AI Agents.

### Core product capabilities

- Remember
- Learn
- Associate
- Consolidate
- Evolve
- Retrieve
- Contextualize

Memory is the first core capability, but not the entirety of the long-term product.

### Impact

- The product architecture needs to support the evolution of cognitive capabilities beyond memory.
- The initial phase still focuses on Memory Foundation.
- A complete Agent Runtime is not built.
- Responsibilities such as Planning and Tool Execution are not assumed.

---

## 3. ADR-002: Project name provisionally set to Hippora

**Status:** Proposed

### Background

The project needs a name that evokes the brain, cognition, and memory, while also carrying an independent software brand identity.

### Decision

Provisionally use **Hippora**.

The name is inspired by the Hippocampus.

### Impact

- Documentation and engineering uniformly use Hippora for now.
- The name remains provisional.
- Trademark, domain, company name, and open-source repository name have not yet been verified.

---

## 4. ADR-003: Adopt a modular monolith architecture

**Status:** Accepted

### Background

The first version needs to control engineering complexity while preserving module boundaries for long-term extensibility.

### Decision

Adopt a Modular Monolith.

### Rejected alternative

Splitting into microservices directly in the first version.

### Rationale

- There is currently no clear need for independent scaling.
- Microservices increase deployment, communication, and operations cost.
- A modular monolith can maintain clear boundaries.
- Modules can be split later based on actual load.

### Impact

- Modules interact through interfaces.
- Arbitrary cross-module access to internal implementations is not allowed.
- Module-level tests need to be established.

---

## 5. ADR-004: Decouple the Cognitive Core from infrastructure

**Status:** Accepted

### Background

Hippora needs to support both Desktop and SaaS forms, and to allow swapping databases and model providers.

### Decision

The Cognitive Core does not directly depend on:

- SQLite.
- PostgreSQL.
- A specific LLM SDK.
- A specific Embedding Provider.
- The Agent Runtime.

Adopt the Ports and Adapters design.

### Impact

- Establish a Storage Port.
- Establish a Model Port.
- Establish an Embedding Port.
- Establish a Search Port.
- Specific technologies are implemented through Adapters.

---

## 6. ADR-005: Desktop first version uses SQLite

**Status:** Accepted

### Background

Desktop is the first product form and requires local deployment, low maintenance cost, and simple data management.

### Decision

The Desktop first version adopts SQLite.

### Rationale

- Single-machine operation.
- Simple deployment.
- No additional database service required.
- Suitable for the initial data scale.
- Supports transactions and indexes.

### Constraint

SQLite is only a storage adapter, not a dependency of the Cognitive Core.

### Pending validation

- Chinese FTS.
- Vector retrieval.
- Concurrent writes.
- Performance at large data volumes.
- Backup and migration.

---

## 7. ADR-006: SaaS uses an independent server-side database

**Status:** Accepted (architectural principle); database selection Proposed

### Background

SaaS needs to support multi-tenancy, concurrent access, and server-side operations.

### Decision

SaaS does not directly reuse Desktop's database deployment approach, but adopts an independent server-side database architecture.

PostgreSQL is the current candidate.

### Impact

- SaaS uses an independent Storage Adapter.
- Database selection needs multi-tenancy and performance validation.
- Desktop and SaaS share the domain model and core cognitive logic.

### Unfrozen items

- Whether to adopt PostgreSQL.
- Whether to use pgvector.
- Whether to use a shared Schema.
- Whether to use Row-Level Security.

---

## 8. ADR-007: Desktop and SaaS share the domain model and Cognitive Core

**Status:** Accepted

### Background

The cognitive capabilities of the two product forms should remain consistent.

### Decision

Shared:

- Domain Model.
- Cognitive Core.
- Formation Logic.
- Retrieval Logic.
- Lifecycle Logic.
- Context Assembly.
- Evaluation Logic.

Independent:

- Storage Adapter.
- Identity.
- Tenant Management.
- Billing.
- Deployment.
- Admin Console.

### Impact

Clear boundaries must be established between the domain layer and the deployment layer.

---

## 9. ADR-008: The storage layer adopts an adaptable architecture

**Status:** Accepted

### Background

The product needs to adapt to different databases for Desktop and SaaS.

### Decision

Establish a Storage Abstraction.

### Principles

- Define Repositories in terms of domain operations.
- Do not replicate database vendor APIs.
- Do not over-abstract for unused capabilities.
- Allow different Adapters to have different internal implementations.

### Impact

The first version implements only the SQLite Adapter and is not required to support multiple databases simultaneously.

---

## 10. ADR-009: Memory uses a two-axis classification system

**Status:** Accepted

### Background

Early memory classification easily mixes cognitive function with content semantics.

### Decision

Adopt two independent dimensions.

**Cognitive Type:**

- Working
- Episodic
- Semantic
- Procedural
- Relational

**Content Category:**

- Preference
- Project Fact
- Decision
- Lesson
- Procedure
- Task Summary
- Goal
- Constraint
- Profile Fact

### Impact

- The database stores the two fields separately.
- Classification evaluation is computed separately.
- The two groups of types must not be merged into a single enum.

---

## 11. ADR-010: Memory formation adopts Rules-first + LLM Pipeline

**Status:** Accepted

### Background

If every event passes through multiple LLM calls, it produces high cost and latency.

### Decision

Adopt:

Rules Filtering → LLM Structured Extraction → Validation → Candidate Resolution → Persistence.

### Rule-first handles

- Format checking.
- Idempotency.
- Permissions.
- Simple filtering.
- Hash-based deduplication.
- Time and state validation.

### LLM handles

- Candidate memory extraction.
- Complex classification.
- Semantic duplicate judgment.
- Conflict explanation.
- Complex relationship recognition.
- Knowledge consolidation.

### Impact

- LLM calls are selected per task.
- Model routing is supported.
- Asynchronous processing is supported.
- Quality, cost, and latency must be recorded.

---

## 12. ADR-011: Isolate online retrieval from background memory processing

**Status:** Accepted

### Background

Extraction, Embedding, and Consolidation may be time-consuming and must not block the Agent's real-time context requests.

### Decision

Split into:

Online Path:

- Retrieval.
- Ranking.
- Context Assembly.

Background Path:

- Extraction.
- Deduplication.
- Embedding.
- Consolidation.
- Indexing.

### Impact

- Desktop uses a local Worker.
- SaaS uses a server-side task system.
- Tasks need idempotency, retry, and recovery.
- Retrieval must handle the case where the index has not yet been updated.

---

## 13. ADR-012: API, MCP, and SDK share business logic

**Status:** Accepted

### Background

Hippora needs to support multiple ways for Agents to integrate.

### Decision

The HTTP API, MCP, and SDK share Application Services.

### Impact

- The API and MCP must not implement memory logic separately.
- The SDK is only a client wrapper.
- Tool Schema and API Contract require version management.

---

## 14. ADR-013: Raw conversations are not replicated by default

**Status:** Accepted

### Background

Raw conversations may contain a large amount of private information; replicating all of it increases storage and privacy risk.

### Decision

Save by default:

- Structured memory.
- Source indexes.
- Necessary evidence locations.
- Processing metadata.

Do not replicate the entire raw conversation by default.

### Impact

- Source Reference needs to be stable.
- Source invalidation needs to be identifiable.
- Users can configure whether to retain additional evidence.
- Full provenance must not be fabricated when the source is inaccessible.

---

## 15. ADR-014: Adopt Evaluation-driven Development

**Status:** Accepted

### Background

The quality of a memory system cannot be judged through simple feature demonstrations.

### Decision

All core cognitive capabilities must have reproducible evaluation.

### Key metrics

- Extraction Precision / Recall / F1.
- Duplicate Detection Accuracy.
- Conflict Resolution Accuracy.
- Retrieval Precision@K / Recall@K.
- MRR / nDCG.
- Temporal Accuracy.
- Deletion Correctness.
- Scope Isolation.
- Latency / Cost.

### Impact

- Stage 0 must establish an evaluation set.
- Every model or strategy change requires regression testing.
- Subjective demonstration effects must not be the sole quality standard.

---

## 16. ADR-015: First version adopts Agent-agnostic integration

**Status:** Accepted

### Background

Hippora needs to serve multiple Agents, not be bound to a single Agent product.

### Decision

The first version uses a unified HTTP API and MCP as the basic integration method.

The Agent Adapter is responsible for adapting different Agents' event formats.

### Impact

- Agent types are not hard-coded in the Cognitive Core.
- Agent-specific functionality is placed in the Adapter.
- Integrating a new Agent should not require modifying the core domain model.

---

## 17. ADR-016: First version adopts a local job table and Worker

**Status:** Accepted (verified in Stage 0)

**Status:** Proposed

### Background

Desktop needs to execute asynchronous tasks, but there is currently no need to introduce a separate message middleware.

### Decision proposal

Use a SQLite Job Table + Local Worker.

### Advantages

- Simple deployment.
- No additional service required.
- Task state is persistable.
- Supports recovery after application restart.

### Pending validation

- Concurrent execution.
- Locking mechanism.
- Task backlog.
- Failure retry.
- Database lock contention.

---

## 18. ADR-017: First version adopts Hybrid Retrieval

**Status:** Accepted (verified in Stage 0)

### Background

Single-method vector retrieval cannot adequately cover precise keyword, entity, and temporal queries.

### Decision proposal

Adopt:

- Exact Lookup
- Keyword Retrieval
- Vector Retrieval

Add Entity Retrieval and Temporal Retrieval later as needed.

Validate RRF for candidate fusion first.

### Pending validation

- Chinese FTS performance.
- Embedding model quality.
- RRF versus weighted fusion comparison.
- Retrieval latency and cost.
- Context Relevance.

---

## 18b. ADR-018: Chinese full-text search uses FTS5 trigram + bigram fallback

**Status:** Accepted (verified in Stage 0)

### Background

SQLite FTS5 is the first-version candidate full-text index for Desktop. Chinese retrieval effectiveness needed verification.

### Verified findings

- FTS5's default `unicode61` tokenizer does **not** segment Chinese (an entire Chinese run is treated as one token), so Chinese keyword search largely fails.
- The `trigram` tokenizer segments Chinese runs of ≥3 characters, but 2-character words cannot match.
- Mixed Chinese+English queries must be tokenized per word (not concatenated into a space-less phrase), otherwise ASCII word boundaries are destroyed.

### Decision

- Use FTS5 `trigram` tokenizer for the full-text index.
- Chinese runs of ≥3 characters and ASCII words go through FTS5 MATCH.
- Chinese queries shorter than 3 characters use a `LIKE '%word%'` bigram fallback.
- Mixed queries are split on whitespace and OR-combined.

### Impact

- 2-character Chinese word search uses LIKE (unindexed; acceptable at small scale).
- A dedicated Chinese tokenizer can later replace the tokenizer without changing the retrieval pipeline.

---

## 18c. ADR-019: Vector retrieval uses a local lexical-vector baseline

**Status:** Accepted (verified in Stage 0)

### Background

Vector retrieval depends on an embedding model. Stage 0 testing found the Flowrig gateway currently provides **no embedding model** (`/v1/models` lists none; common embedding model names are unavailable).

### Decision

- Decouple the vector implementation behind a `Vector Port` (`Embedder` + `VectorIndex` pluggable interfaces).
- Use a **local lexical vector** (bigram-hashed sparse vector + cosine similarity, pure Go, zero dependencies) as the baseline to get hybrid retrieval + RRF working.
- Once an embedding model is available, swap the `Embedder` adapter; the retrieval pipeline is unchanged.

### Impact

- Lexical vectors recall only memories sharing lexical features; cross-paraphrase semantic matching (e.g. "数据存储方案" → "数据库") is not supported.
- A similarity threshold (currently 0.15) is required to filter weak candidates, otherwise Precision drops significantly.

---

## 18d. ADR-020: Background tasks use a DB job table + lease claiming

**Status:** Accepted (verified in Stage 0)

### Background

Time-consuming operations (LLM extraction, entity extraction) must be isolated from online retrieval (ADR-011).

### Decision

- Desktop uses a SQLite `jobs` table + a single polling Worker (no Redis/Kafka).
- Claiming uses a single `UPDATE ... RETURNING` atomically: claim a `pending` job or a `processing` job whose lease has expired.
- Expired leases can be reclaimed by another Worker (crash recovery).
- Failures go to `retrying` with exponential backoff; exceeding `max_attempts` terminates.

### Verified

- Event ingestion returns `pending` immediately; the Worker asynchronously extracts → persists → `processed`.
- A second Worker can reclaim a job after lease expiry (unit test `TestWorkerLeaseRecovery`).

---

## 19. Current Decision Status Summary

| ADR | Decision topic | Status |
|---|---|---|
| ADR-001 | Cognitive Engine positioning | Accepted |
| ADR-002 | Hippora naming | Proposed |
| ADR-003 | Modular monolith | Accepted |
| ADR-004 | Cognitive Core decoupling | Accepted |
| ADR-005 | Desktop uses SQLite | Accepted |
| ADR-006 | SaaS independent server-side database | Principle Accepted, specific selection Proposed |
| ADR-007 | Desktop / SaaS shared core | Accepted |
| ADR-008 | Storage Abstraction | Accepted |
| ADR-009 | Two-axis memory classification | Accepted |
| ADR-010 | Rules-first + LLM Pipeline | Accepted |
| ADR-011 | Online and background isolation | Accepted |
| ADR-012 | API / MCP / SDK shared business logic | Accepted |
| ADR-013 | Raw conversations not replicated by default | Accepted |
| ADR-014 | Evaluation-driven Development | Accepted |
| ADR-015 | Agent-agnostic | Accepted |
| ADR-016 | Local job table + Worker | Accepted |
| ADR-017 | Hybrid Retrieval | Accepted |
| ADR-018 | FTS5 trigram + bigram fallback | Accepted |
| ADR-019 | Local lexical-vector baseline | Accepted |
| ADR-020 | DB job table + lease claiming | Accepted |

## 20. ADR Update Rules

ADRs must be updated in the following situations:

- The database selection changes.
- The core domain model changes.
- New infrastructure is introduced.
- The Desktop / SaaS shared boundary changes.
- The memory classification system changes.
- The security and permission model changes.
- The Agent integration method changes.
- Major performance optimizations change architectural boundaries.

Once an ADR is superseded by a new decision, the historical record should be retained, not deleted directly.
