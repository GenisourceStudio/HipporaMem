# HipporaMem — Breaking Refactor Architecture

**Status:** Approved target architecture baseline  
**Refactor type:** Breaking refactor; no compatibility promise for old internal APIs or schemas  
**Scope:** Single-machine open-source edition  
**Confirmed decisions:** Unified Event = normalized; Domain Module = policy; Extensions = independent

> This document defines the target architecture for the refactor. During the refactor, it takes precedence over conflicting design choices in legacy architecture documents. Legacy documents are retained temporarily and should be reconciled after the corresponding implementation stages are complete.

## 1. Goals and Non-goals

HipporaMem is a general-purpose Agent Cognitive Memory Engine. It provides a shared, searchable, evolving long-term memory foundation for multiple agents on one personal computer.

Goals:
- Read different Agent session formats through read-only Agent Adapters.
- Normalize source records into a unified in-memory Session Event contract.
- Provide domain-independent memory lifecycle, graph, retrieval, and operation auditing in Core.
- Express business differences through Domain Policies such as Project Development and Emotional Companion.
- Provide optional Evidence, Versioning, Notes/Wiki, and Dreaming through independent Extensions.
- Isolate database implementations behind Storage Ports; SQLite + WAL is the first adapter.

Non-goals:
- Persisting complete Agent Raw Sessions or complete Unified Events.
- Taking ownership of, modifying, or moving Agent session files.
- Embedding domain-specific semantics in Core.
- Dynamic plugin loading, microservices, SaaS, multi-tenancy, or database migration in the first stage.
- Compatibility layers for legacy internal APIs or database schemas.

## 2. Confirmed Architecture Decisions

| Decision | Selected approach | Required constraint |
|---|---|---|
| Unified Event | normalized | Events flow in memory; no full Event Store |
| Domain Module | policy | Domain behavior uses statically registered policy interfaces, not a dynamic plugin system |
| Extensions | independent | Each extension owns its module, schema/migrations, and lifecycle; Core has no dependency on extensions |

Important distinctions:
- Memory Operations are durable records of HipporaMem's own memory mutations, not Session Events.
- Source Locators and Checkpoints are metadata for provenance and incremental reading, not copies of Raw Sessions.
- Agent Adapter and Storage Adapter are separate integration boundaries.

## 3. System Architecture

```text
Agent Applications
       |
       v
Agent Adapter Layer
 Discovery / Reader / Parser / Normalizer
       |                 Checkpoint
       v
Unified Session Event (in-memory only)
       |
       v
Memory Orchestrator
       |
       +------ Domain Policy Registry
       |       Project / Companion / Other
       |
       +------ Model / Embedding Providers
       |
       v
HipporaMem Core
 Memory Lifecycle / Graph / Retrieval / Operations
       |
       +------ Core Storage Port
       |       SQLite Adapter (WAL)
       |
       +------ Extension Contracts
               Evidence / Versioning / Notes-Wiki / Dreaming
```

## 4. Module Responsibilities

### 4.1 Agent Adapter Layer

Each Adapter handles one Agent source format and exposes normalized Session Events to the Runtime.

Responsibilities:
- Discovery: locate sessions and data sources.
- Reader: read source records without mutation.
- Parser: parse Agent-specific formats.
- Normalizer: map source records to the common event contract.
- Checkpoint: persist cursors, source fingerprints, and progress.
- Runtime: schedule scans, incremental reads, retries, and idempotent processing.

Constraints:
- Never write to or modify Agent source files.
- Never call SQL or the Storage Adapter directly.
- Never implement domain-specific memory extraction inside an Adapter.
- Do not assume all Agents expose identical event granularity.
- Prefer stable source locators; if a source has no stable event ID, combine an Adapter-generated content fingerprint with a cursor.

Illustrative contract (final signatures are frozen during implementation):

```go
type AgentAdapter interface {
    Name() string
    Discover(ctx context.Context) ([]SessionRef, error)
    Read(ctx context.Context, ref SessionRef, cursor Cursor) (ReadBatch, error)
    Normalize(ctx context.Context, ref SessionRef, record RawRecord) ([]SessionEvent, error)
}
```

CheckpointStore is a separate Runtime dependency; an Adapter does not need to own database persistence.

### 4.1.1 First Adapter: Pi Agent

The first format adapter is under `internal/agent/adapters/pi` and reads Pi Agent JSONL session files. Its current implementation boundary:
- Discovery scans JSONL session files under a configurable directory (default `~/.pi/agent/sessions`).
- The Reader is read-only and incremental. Its cursor combines a byte offset with a SHA-256 hash of the consumed prefix; incomplete trailing lines are not consumed.
- Source fingerprints and cursor-prefix verification detect session replacement, truncation, or edits to already-read content.
- The initial Normalizer emits text messages, tool results, compaction summaries, branch summaries, and custom messages.
- Thinking blocks, image Base64 payloads, and tool-call arguments are excluded from the default memory input body.
- Raw JSONL payloads exist only in the in-memory sync batch and are not written to Checkpoint or Core DB.

The Pi Adapter is wired into the local Composition Root under `internal/bootstrap`. Synthetic JSONL fixtures, Runtime/Policy/Extractor/Core/SQLite/FTS synthetic E2E, and HTTP Stub tests exist. A read-only audit of the user's real Pi directory has also completed. **However, live LLM Gateway extraction, real Core writes, Ollama Vector initialization, and live Retrieval have not passed end-to-end acceptance**. Keep synthetic E2E implementation distinct from live production acceptance. Every additional Agent still requires its own Adapter, format fixtures, and contract tests.

### 4.2 Unified Session Event

SessionEvent is a short-lived cross-Agent input contract, not a durable domain entity.

Suggested fields:
- event_id: stable event identifier generated or mapped by the Adapter.
- agent_id, session_id: source Agent and session.
- event_type: common types such as message, tool_call, tool_result, approval, and session_boundary.
- actor/role: user, assistant, tool, system, etc.
- content: text or structured content needed for this processing pass.
- occurred_at: source event time.
- source_locator: pointer to the original source location.
- metadata: non-core Agent-specific metadata.

Constraints:
- Events exist only in memory and are released after processing.
- Do not write complete content into Event or Checkpoint tables.
- Core may retain a lightweight source_ref/locator when provenance is needed; richer evidence belongs to the optional Evidence Extension.
- Logs must not include complete private conversation content by default.

### 4.3 Core

Core provides domain-independent memory capabilities:
- Memory Model: memory nodes and scopes.
- Memory Lifecycle: create, update, merge, soft-delete, and decay.
- Memory Graph: relations between memory nodes.
- Retrieval Engine: multi-route retrieval, fusion, graph expansion, reranking, and context assembly.
- Memory Operations: idempotent mutation records and audit trail.
- Orchestrator: coordinates event processing, policies, providers, and storage.

Core must not recognize specific Agent products or branch on Project Development versus Emotional Companion.

### 4.4 Domain Policy

A Domain Policy defines how a domain uses the generic Memory capabilities; it does not implement a second Memory Engine. Core must not depend on concrete Domain Policy implementations.

The common contract lives under `internal/domainpolicy/contract` and provides:
- `Name()`: stable policy name.
- `ShouldProcess(EventContext)`: determine whether this domain processes the event type.
- `ResolveScope(EventContext)`: resolve Core Scope from session context.
- `ExtractionGuidance()`: supply domain-specific extraction guidance.
- `ValidateCandidate(MemoryCandidate)`: validate domain memory types and generic constraints.

Model calls are handled by the Core `MemoryExtractor` Port and Provider Adapters. Policies do not own database connections, parse Agent files, or implement retrieval engines.

Initial minimal built-in policies:

| Policy | Initial Memory Types | Scope / Input Boundary |
|---|---|---|
| Project Development | project_fact, decision, constraint, task, progress, bug, lesson_learned | Project Scope; maps a generic Adapter-provided `workspace_path` to a Project ID |
| Emotional Companion | user_preference, personal_context, relationship_context, important_event, experience, goal | Personal Scope; initially processes direct user messages only, so Assistant output and tool results are not silently treated as user facts |

The policies are explicitly registered at startup through `internal/domainpolicy/registry`. The registry accepts only explicit in-process registrations; it does not scan directories, load Go plugins, or alter Core Schema.

Both policies must share the same Core Domain, Memory Service, Storage Repository, and Retrieval Engine. Their differences are expressed through policy guidance, event selection, Scope resolution, and candidate validation.

### 4.4.1 Agent Event Processing

`internal/agent/application` is the integration layer between the Agent Contract and Core Application:
1. Receive an in-memory Unified Session Event.
2. Select a registered policy through a static Domain Policy Router.
3. Resolve Scope and call the MemoryExtractor.
4. Validate candidates and invoke the Core Memory Service.
5. Derive idempotency keys from the event identity and normalized candidate fingerprint, so candidate reordering or insertion does not change existing candidate identities.

The static Router supports AgentID, SessionID, and Workspace Path conditions. It selects the most-specific matching rule; equal-specificity matches across different policies are explicit errors; unmatched sessions fail closed rather than using an implicit default. Overlapping rules that resolve to the same policy are allowed.

The Agent Event Processor does not persist Unified Events in an Event Store. Memory and Operation Ledger durability are handled by Core transactions and idempotency.

### 4.4.2 Local Composition Root

`internal/bootstrap` is the local application's Composition Root. It assembles Core SQLite, Agent Checkpoint Store, Pi Adapter, Memory Extractor, static Policy Registry/Router, and Agent Runtime into a local Orchestrator with explicit startup and shutdown.

The Composition Root is expected to depend on concrete Adapters. Core Domain and Core Application do not depend on Bootstrap or concrete Adapters. HTTP/MCP runtime cutover remains a later stage.

### 4.5 Independent Extensions

Extensions are optional capability packages, not required Core dependencies.

Initial candidates:
- Evidence: multi-source evidence, source confidence, and citation links.
- Versioning: historical memory content and diffs.
- Notes/Wiki: Markdown knowledge expression, pages, and links.
- Dreaming: background organization, merging, abstraction, and reinforcement.

Every extension must:
- Own an independent package, schema, and versioned migrations.
- Register through an explicit Extension Contract.
- Declare required Core APIs / capabilities.
- Expose Initialize / Start / Stop lifecycle.
- Be independently enabled or disabled.
- Leave Core fully functional when disabled.
- Avoid modifying Core-owned tables; associate with Memory through stable IDs and public APIs.

The first stage builds only the minimal Extension Contract / Registry. Full implementations of all extensions are deferred. Dynamic Go plugin loading is out of scope.

## 5. Core Domain Model and Minimal Schema

### 5.1 Core-owned data

| Table | Responsibility | Notes |
|---|---|---|
| memories | canonical memory nodes | authoritative Core records |
| memory_relations | memory graph edges | connects Memory nodes |
| memory_operations | memory mutation log | does not store complete Session Events |
| memory_fts | FTS5 derived index | rebuildable from memories |

Suggested memories fields:
- id, content, memory_type
- scope_type / scope_id (or an equivalent explicit Scope structure)
- importance, confidence, status
- tags_json, entities_json, metadata_json
- source_ref (optional lightweight locator)
- access_count, last_accessed_at
- created_at, updated_at, deleted_at

Design notes:
- Domains may register memory_type values; Core treats them as identifiers and does not hard-code domain semantics.
- Scope defines visibility boundaries; Domain defines semantic policy. They are not interchangeable.
- entities may remain JSON metadata initially; a separate Entity subsystem is not mandatory.
- Embeddings are rebuildable derived data. Existing implementations may be reused behind Provider/Index Ports, but Core must not depend on a concrete vector database.
- Confidence and importance are separate concepts.

Suggested memory_relations fields:
- id, source_memory_id, target_memory_id
- relation_type, weight, metadata_json, created_at

Suggested memory_operations fields:
- id, operation_type, target_memory_id, result_object_id
- idempotency_key, fingerprint, status, summary, created_at

The fingerprint is a hash of the canonical operation request and detects reuse of one idempotency key for a different request. Operations retain a result-object reference and a short summary, not the full raw conversation or original request body.

### 5.2 Agent Integration-owned data

The Agent Integration module owns `adapter_checkpoints`. It may share the same SQLite file with Core, but it is not part of the Core Memory Schema. Agent Integration uses its own `adapter_schema_migrations` namespace and version lifecycle.

Suggested fields:
- adapter_name, agent_id, session_id
- cursor_value, source_fingerprint
- last_event_key, updated_at

Checkpoints store only metadata required for incremental reads and recovery. They must never contain RawRecord payloads, SessionEvent bodies, or complete sessions. Core Schema migrations do not create or upgrade Agent Integration tables.

### 5.3 Extension-owned schemas

| Extension | Example independent schema |
|---|---|
| Evidence | memory_evidence, evidence_links |
| Versioning | memory_versions |
| Notes/Wiki | notes, wiki_pages, wiki_links |
| Dreaming | dreaming_runs, dreaming_candidates |

A shared SQLite file does not imply shared table ownership. Each Extension owns its migration namespace and version.

## 6. Consistency, Idempotency, and Transaction Boundaries

Without a persisted Unified Event Store, recovery cannot depend on replaying stored events. Use this processing protocol:

1. Adapter reads a batch and produces stable event keys and source locators.
2. Runtime passes normalized events to the Orchestrator.
3. Orchestrator invokes Domain Policy and Model Provider to produce candidates.
4. Core commits Memory, Relation, Operation, and required index changes within a clear transaction boundary.
5. Runtime advances the corresponding Checkpoint only after Core confirms the processing result.
6. If the Memory transaction succeeds but Checkpoint update fails, replay must be deduplicated through stable idempotency/source keys.
7. If processing fails, the Checkpoint remains retryable; retries must not create duplicate memories.

Memory writes and Checkpoint updates may belong to different transaction boundaries, so they are not inherently atomic. Idempotency keys must span candidate processing and persistence.

## 7. Retrieval Engine

Core provides one shared retrieval pipeline:

1. Query normalization / intent hints.
2. Scope filtering (must be re-applied to final results).
3. Candidate retrieval: FTS5, optional Vector, Entity/Tag, Recency.
4. Fusion: RRF.
5. Graph expansion with bounded depth, fan-out, and candidate count.
6. Reranking using relevance, importance, confidence, freshness, and access signals.
7. Context assembly under a token budget.

Each Recall Route returns Memory candidates in descending relevance order. Core ignores incomparable raw scores across routes and applies rank-based RRF. Scope, deleted-state, and Archived visibility are rechecked before fusion. Bounded Graph Expansion runs after multi-route fusion and is constrained by depth, fan-out, and total candidate count.

Implemented:
- FTS5 is the default keyword-recall Route; Vector is optional and fused with FTS5 using RRF.
- Core defines only Vector / VectorEmbedder / VectorIndex Ports and does not depend on concrete model or database implementations.
- The optional SQLite Vector Index owns independent `vector_index_schema_migrations` and `memory_vectors` tables. It shares the SQLite file with Core but has an independent schema lifecycle.
- LexVec provides a local lexical-vector baseline without a model service. The Ollama Adapter resolves the model manifest digest before use and isolates vector namespaces by model identity.
- Vector writes occur after the canonical Core Memory/Operation transaction commits. A derived-index failure does not roll back Memory; an idempotent retry can repair the index.
- Vector upserts verify Memory `UpdatedAt`; queries join canonical Core Memory and re-apply Scope, lifecycle, and revision checks to prevent stale-vector overwrite or leakage.
- `RebuildVectorIndex` backfills active/archived Memories using ID pagination. Current vectors are skipped, and an old snapshot cannot overwrite a newer revision.

The current implementation includes the default FTS5 Route, optional Vector Route, Entity/Tag/Recency metadata Routes, RRF, bounded Graph Expansion, an optional Reranker Port, Source-aware Memory Merge, and Relation Type Policy. A pure-Go HNSW prototype and Exact-comparison evaluation tool exist, but HNSW has not been approved as the default path. Stage 6.3.32/6.3.33 provide live-Ollama/HNSW evaluation and local Bootstrap tooling; **this does not mean the user's real Gateway/Ollama integration or real-data quality evaluation has passed**. Remaining work includes a concrete Reranker Provider, live vector-retrieval evaluation, HNSW admission, and large-scale performance reports. A dedicated vector database is not a first-release prerequisite.

## 8. Storage Port

Core Application depends on Storage Ports; the SQLite Adapter implements them.

Minimum boundaries:
- MemoryRepository
- RelationRepository
- OperationRepository
- UnitOfWork / TransactionManager
- MigrationRunner

SQLite requirements:
- WAL mode, foreign keys, and busy timeout.
- An explicit write strategy; WAL does not turn SQLite into a multi-writer database.
- FTS5 consistency with canonical Memory writes, or a clearly rebuildable post-transaction indexing strategy.
- Versioned migrations with ordering and failure/rollback behavior.
- Database-specific SQL, error codes, and types must not leak into Core Domain.

ModelProvider, EmbeddingProvider, and optional VectorIndex are injected through Ports, but are not part of the Storage Adapter.

## 9. Module Dependency Rules

| Module | May depend on | Must not depend on |
|---|---|---|
| Core Domain | standard library, domain types | SQLite, Agent Adapters, Domain implementations, Extension implementations |
| Core Application | Core Domain, Ports | concrete database drivers, Agent file formats |
| Agent Adapter | Adapter Contract, Unified Event | Core SQL, domain policy details |
| Domain Policy | Policy Contract, common models | SQLite, Agent Parser, private Extension implementations |
| Extension | Extension Contract, public Core API | Core internals, other Extensions' private tables |
| Storage Adapter | Storage Port, database driver | Agent Adapter, Domain Policy |

## 10. Suggested Code Organization

```text
internal/
  core/
    domain/
    application/
    ports/
    retrieval/
  agent/
    contract/
    runtime/
    checkpoint/
    adapters/
  domainpolicy/
    contract/
    registry/
    builtin/
      project/
      companion/
  extensions/
    contract/
    registry/
    evidence/
    versioning/
    notes/
    dreaming/
  storage/
    sqlite/
      migrations/
  providers/
    model/
    embedding/
  interfaces/
    http/
    mcp/
```

This is a target boundary, not a requirement to create every empty directory in one commit. Add packages as stages need them.

## 11. Legacy Module Disposition

| Existing module/capability | Target disposition |
|---|---|
| Memory | Rebuild as Core Memory Model |
| Entity | Initially reduce to Memory Metadata; decide on a separate entity index only if audit proves it necessary |
| Relation | Rebuild as Memory Graph |
| MemoryVersion | Move to Versioning Extension |
| Source | Keep lightweight Source Locator in Core; richer evidence moves to Evidence Extension |
| Event | Split into in-memory Unified Session Event and durable Memory Operation |
| Job / Worker | Repartition across Core Operations, Agent Runtime, and Extension Jobs |
| Retrieval | Rebuild as generic Retrieval Engine |
| SQLite | Rebuild as Storage Port Adapter |
| HTTP / MCP | Rebind to the shared Application API |
| Embedding / Vector | Provider / Index Ports; reuse validated implementations without coupling Core |

Disposition must be based on the Stage 0 code audit; do not delete code mechanically based on filenames. Reuse proven algorithms and tests where appropriate, but do not preserve legacy internal APIs or schemas as a goal.

## 12. Security and Privacy

- Raw Sessions are read-only; never copy or modify them.
- Unified Events are not persisted by default.
- Logs exclude full message bodies, tool arguments, or sensitive data by default.
- Source Locators may contain local paths and must be redacted in APIs and logs.
- Scope filtering applies to every retrieval route and graph expansion result.
- Corrections, deletion, and expiration must prevent stale values from being re-injected.
- Emotional Companion policies must not turn a one-time emotional statement into a permanent personality fact; preserve confidence, temporal context, and correction behavior.

## 13. Architecture Invariants

1. Core can create and retrieve Memory through APIs without an Agent Adapter.
2. Multiple Agent Adapters can feed one Core.
3. Raw Sessions are never written into the HipporaMem database.
4. Unified Session Events do not form a persistent Event Store.
5. Memory and Relation writes have explicit transaction boundaries.
6. Event replay does not create duplicate Memory.
7. Both Domain Policies use the same Core and Storage.
8. Core runs with all Extensions disabled.
9. Core Domain depends on neither SQLite nor concrete Providers.
10. All retrieval routes enforce Scope and deleted-state filtering.

## 14. Explicitly Deferred

- Full Notes/Wiki editor and knowledge workspace.
- Full Evidence / Versioning / Dreaming features.
- Dynamic plugin loading.
- Microservices and distributed queues.
- PostgreSQL Adapter implementation.
- Automated writes into Agent files or session takeover.

These capabilities must not block the Core refactor.
## 12. Structured Memory and Notes/Wiki

These are complementary knowledge representations, not one record type:
- Structured Memory is atomic, addressable, updateable, relational knowledge suited to preferences, project facts, constraints, decisions, task progress, and lessons.
- Notes/Wiki is organized Markdown suited to project overviews, architecture notes, decision records, technical topics, and cross-memory summaries.
- Connect them through stable IDs and explicit references. Notes may cite Memories and Memories may link to Notes; do not blindly split whole documents into duplicate Memory records.
- Notes/Wiki is an independent Extension owning document bodies, links, versions, and its schema/migrations. Core neither owns Note tables nor depends on the Extension to start.
- Expose both through a unified Retrieval Port with type, provenance, Scope, update time, and location metadata. Context Assembly selects Memories, document passages, or both.
- Document chunks and FTS/Vector indexes are rebuildable derived data; canonical content remains owned by Notes/Wiki.
- A Wiki UI is not a first-release prerequisite. Freeze the Extension Contract, stable references, and unified retrieval-result contract first.

## 13. Target Retrieval and Context Pipeline

Query + Agent Identity + Visible Scopes → Query Understanding → FTS / Vector / Metadata / Graph Routes → RRF Fusion → Bounded Graph Expansion → Optional Reranker → Scope/Lifecycle Revalidation → Memory + Notes/Wiki Candidates → Context Assembly (deduplication, token budget, provenance) → Context Bundle.

Scope and lifecycle are security boundaries and must be checked during retrieval, expansion, and final assembly. A reranker may only reorder authorized candidates; it cannot introduce candidates or widen visibility. FTS and Vector are derived indexes; canonical data remains owned by its module.

## 14. Runtime and Reliability Boundaries

- Start with a Go modular monolith and local workers; microservices and an external broker are not prerequisites.
- SQLite + WAL is the first storage implementation. Core, Agent Checkpoints, Vector Index, and Extensions may share one file while retaining separate table ownership and migration namespaces.
- Storage Ports express domain capabilities without leaking SQLite-specific SQL types. Future database adapters do not imply a first-release database migration feature.
- Commit canonical data separately from derived-index updates. Derived-index failures must be retryable/rebuildable and must not roll back committed canonical Memories.
- Backup/restore covers Core, Checkpoints, and enabled Extension data, with explicit WAL consistency, restore ordering, and version policy.
- Deletion propagates to FTS, Vector, caches, and derived content; Extension references need explicit invalidation semantics.
- Raw Agent Sessions do not enter Core. Only Policy-selected event content may be sent to the configured LLM Provider. Logs must not record session bodies, tokens, or credentials by default.

## 15. Architecture Decisions Still Required

Define ADRs for Memory Versioning/Evidence ownership; Notes/Wiki canonical format, references, indexing, and deletion; Vector namespaces and embedding upgrades; HNSW admission/persistence/recovery; Worker retries, leases, and shutdown; multi-Agent identity and Scope authorization; SQLite backup/restore and migration recovery.

Task status is maintained in the companion Master Implementation Backlog; near-term stage order is maintained in the Breaking Refactor Execution Plan.
