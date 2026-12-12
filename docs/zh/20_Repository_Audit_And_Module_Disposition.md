# Stage 0 — Repository Audit & Module Disposition

> Audit target: `refactor/breaking-cognitive-core` at `7f9490bf6087a3599eb42a0a36681c5f60e104c8` (2026-12-10).
> Base: `master` at `03875fc417d8cd982e68b1662eaab9dcb9f4d3e8`.
> Scope: static repository/code-path audit from GitHub source. This is not a claim that the full test suite was rerun locally.

## 1. Executive decision

Proceed with a **breaking reconstruction**, not an incremental refactor.

The repository contains useful algorithms and tests, but its current runtime and persistence model do not match the approved architecture. In particular:

- Agent Session reading/normalization is not implemented. HTTP and MCP currently accept text submitted by callers.
- Normalized events are persisted in `events`; formation jobs persist the submitted text in `jobs.payload_json`.
- The optional SoMem-style summary path persists raw turns in `summary_pending.turns_json` and serialized summary job payloads.
- The current application layer combines ingestion, lifecycle resolution, retrieval, vector indexing, job orchestration, evaluation and summary concerns.
- Entity/Relation persistence exists, but the transaction contract does not expose entity/relation repositories, and retrieval does not yet implement the target bounded graph expansion.

These are architectural mismatches, not isolated defects. Do not preserve the old internal interfaces or database schema for compatibility.

## 2. Repository baseline

| Item | Observed |
|---|---|
| Language | Go |
| Module | `hippora` |
| Go directive | `1.27.1` |
| Main dependency set | `modernc.org/sqlite v1.64.0`, `gopkg.in/yaml.v3 v3.0.1` |
| SQLite migrations | schema versions 1–8 |
| Main runtime entrypoints | `cmd/hippora`, `cmd/hippora-mcp` |
| Other commands | eval, eval-locomo, eval-locomo-summary, admin, inspector |
| Integration surfaces | HTTP API, stdio MCP |
| CI | `go test ./...`, `go test -race ./...`, `go vet ./...` |
| Latest observed PR CI | successful for PR #29 head `7f9490b` |

The CI result is from GitHub Actions for the documentation PR head. It confirms the repository's existing checks passed on that commit; it is not a fresh local run performed as part of this audit.

## 3. Actual current data flow

### Ingestion

`HTTP/MCP request → app.IngestService.Ingest → domain.Event → SQLite events + jobs → app.Worker → app.IngestService.ProcessFormation → Model.Extract → Resolver → Memory/Version/Source persistence → optional vector indexing`

Observed implementation details:

- `IngestService.Ingest` receives `Content.Text` directly.
- It creates a persistent `domain.Event`.
- It creates a `domain.Job` whose JSON payload includes both `event_id` and the full text.
- The worker claims jobs from SQLite and calls the extraction pipeline.
- Event idempotency is implemented with a separate SQLite registry and scoped keys.
- This is a valid durable job-queue pattern, but it is not the approved in-memory Unified Session Event model.

### Summary path

`HTTP/MCP event → SummaryTrigger.Observe → summary_pending.turns_json → SummaryService job payload → Worker → SummaryService.Generate → summaries + FTS`

This path stores turn text in SQLite. It is currently optional and disabled by default, but it violates the new default boundary if treated as part of Core. Reassess it as a separate extension (e.g. Dreaming/Consolidation) or remove it from the first Core release.

### Retrieval

Current retrieval combines:
- Exact memory-ID lookup.
- SQLite FTS5 trigram keyword search, with a short-CJK substring/bigram fallback.
- Optional vector retrieval through a persistent SQLite vector index.
- RRF fusion, deduplication and token-budgeted context assembly.

These are useful implementations to benchmark and selectively reuse. The target design still needs explicit scope filtering, route fusion, bounded graph expansion, reranking and context assembly under clean Core contracts.

## 4. Old-to-new module disposition

| Current area | Decision | Target ownership / notes |
|---|---|---|
| `internal/domain/memory.go` — Memory | REWRITE / KEEP CONCEPTS | Rebuild the canonical Core Memory model; retain lifecycle and scope concepts after contract review. |
| `MemoryVersion` | MOVE TO EXTENSION | Versioning extension owns immutable snapshots and its schema. Core must not depend on it. |
| `Source` | SPLIT | Keep a minimal source locator/checkpoint reference in Core; move richer evidence spans, trust and evidence lifecycle to Evidence extension. |
| `Event` + `events` table | REMOVE FROM PERSISTENT CORE | Replace with normalized in-memory Unified Session Event. Do not persist full normalized events or raw session text. |
| `EventScope` / idempotency registry | REWRITE | Use stable adapter event keys and checkpoint semantics; idempotency must be scoped by adapter/session/source identity. |
| `Job` / `jobs` / `Worker` | SPLIT | Core Operation records durable memory mutations; Agent Runtime owns transient processing/retry orchestration; extension jobs remain extension-owned. Do not use a generic job payload as a raw conversation store. |
| `Entity` | MERGE INITIALLY | Start with entity/tag metadata on Memory unless audit/acceptance tests prove a separate entity index is required. Avoid a premature entity subsystem. |
| `Relation`, `MemoryEntity` | REWRITE | Rebuild as the Core Memory Graph with explicit relation types and bounded traversal. |
| `internal/app/ingest.go` | REWRITE | Split adapter ingestion, event normalization, orchestration and memory formation. |
| `internal/app/lifecycle.go` | REUSE ALGORITHMS / REWRITE CONTRACTS | Preserve exact/normalized dedup and semantic resolution ideas; move policy decisions behind Domain Policy. |
| `internal/app/retrieval.go` | REUSE ALGORITHMS / REWRITE | Preserve tested FTS/vector/RRF/context-budget logic where useful; add bounded graph expansion and reranking behind Core APIs. |
| `internal/app/worker.go` | REMOVE / REPLACE | No generic worker in Core. Runtime/extension schedulers own their work loops. |
| `internal/app/summary*.go` | MOVE TO EXTENSION OR EVALUATION | Treat SoMem-style turn distillation as optional consolidation/Dreaming, not mandatory Core memory storage. |
| `internal/storage` | REWRITE PORTS | Keep database abstraction; narrow repositories and transaction boundaries to Core-owned records. |
| `internal/adapters/sqlite` | REWRITE ADAPTER | Fresh schema, WAL, FTS5, explicit transactions and SQLite-specific implementation. No old-schema compatibility requirement. |
| `internal/adapters/embedding`, `lexvec`, `ollama` | KEEP PROVIDER IDEAS / REFACTOR PORTS | Keep provider-specific code behind embedding contracts; separate model identity, embedding and vector-index responsibilities. |
| `internal/adapters/llm` | KEEP TRANSPORT / SPLIT CAPABILITIES | Retain reusable HTTP client/retry behavior; expose focused extraction, resolution and reranking/model ports. |
| `internal/httpapi` | REWIRE | Thin transport adapter over the new Application API; no domain logic. |
| `internal/mcp` | REWIRE | Thin MCP adapter over the same Application API as HTTP. |
| `internal/eval`, `cmd/eval*` | KEEP AS EVALUATION TOOLING | Preserve useful LoCoMo datasets, metrics and regression tests; decouple from production runtime and obsolete storage internals. |
| `cmd/hippora-admin`, `hippora-inspector` | REASSESS | Reconnect after Core APIs stabilize; do not constrain the new domain model to old CLI assumptions. |
| `internal/config` | REWRITE / KEEP CONFIG IDEAS | Separate Core, storage, provider, adapter and extension configuration. |

## 5. Confirmed architecture gaps

### P0 — must be resolved before Core implementation

1. **No Agent Adapter layer**: no first-class session discovery, read-only reader, parser, normalizer or checkpoint implementation exists in the inspected tree.
2. **Persistent Event Store conflicts with decision**: current `events` repository/table must not be carried into the new Core.
3. **Raw conversation duplication**: formation job payload stores submitted text; summary pending and summary jobs also store turn text.
4. **No Core Operation model**: current job/event status is not a substitute for an operation ledger describing committed memory mutations.
5. **Storage transaction contract is incomplete**: `storage.Tx` exposes Memories, Versions, Sources, Events, Jobs and SummaryPending, but not Entities, Relations or Summaries. Some SQLite entity/relation repositories are bound directly to `*sql.DB`, not the active transaction.
6. **Concrete storage leakage**: runtime wiring reaches through the SQLite Store to `DB()` to construct the vector index. The new design must expose a port or adapter composition boundary instead.

### P1 — resolve during Core / retrieval reconstruction

1. Model port is too broad: extraction, comparison, entity extraction, QA, Judge and summary generation are combined.
2. Retrieval currently does not traverse the persisted Relation graph.
3. Summary-specific persistence and triggers are tightly coupled to ingestion/runtime.
4. Domain comments and contracts still describe the earlier staged implementation, not the approved target architecture.
5. The current SQLite schema contains prototype-specific tables and migration history; the new release should use a clean initial schema and clearly require a fresh database.

## 6. Stage 1 implementation sequence

Do not start by editing the existing `internal/app` package in place. Create a clean foundation with compile-time boundaries first.

### 1.1 Core Domain

Create the minimal domain packages/types:
- Memory, MemoryID, Scope and lifecycle values.
- MemoryRelation and relation type vocabulary.
- MemoryOperation (durable record of a committed Core mutation).
- SourceLocator (minimal pointer only; no raw session content).
- Query / RetrievalRequest / RetrievalResult types.

Do not add persisted SessionEvent, generic Job, Notes/Wiki, Evidence or Versioning tables to Core.

### 1.2 Ports

Define focused interfaces:
- MemoryRepository
- RelationRepository
- OperationRepository
- UnitOfWork / TransactionManager
- MigrationRunner
- EmbeddingProvider and VectorIndex (optional retrieval capabilities)

Agent Adapter interfaces are a separate integration boundary and must not import SQLite.

### 1.3 SQLite Adapter

Implement a fresh schema for Core-owned records only:
- `memories`
- `memory_relations`
- `memory_operations`
- `memory_fts` (FTS5)

Use WAL, foreign keys, busy timeout, explicit transaction composition and adapter-level integration tests. Do not add `events`, generic `jobs`, summary-pending, notes, evidence or versions to the Core schema.

### 1.4 Verification gates

Stage 1 is complete only when:
- Core Domain and Ports compile without importing SQLite, HTTP, MCP, Agent Adapter or provider implementations.
- SQLite implements every Core repository and transaction contract.
- Memory + relation + operation writes are atomic.
- FTS rows remain consistent with canonical memory mutations.
- Tests cover rollback, duplicate/idempotent operations, lifecycle constraints, scope isolation and concurrent readers/writers.
- The new database is created from scratch; documentation clearly warns that old prototype DB files are not compatible and should be backed up separately if users need them.

## 7. Agent Adapter feasibility and next audit target

The repository audit confirms that an Agent Adapter is not present. Before implementing one, define a stable contract independent of any specific Agent:

- Discover candidate session sources.
- Read incrementally without modifying source files.
- Parse source-specific raw records.
- Normalize into an in-memory Unified Session Event.
- Emit a stable event key and source locator.
- Advance adapter-owned checkpoint only after the corresponding Core operation commits.
- Replay safely when checkpoint persistence fails.

A concrete adapter should be selected only after inspecting the actual session file formats and access permissions of the target Agents. Do not claim compatibility with an Agent until a fixture-based parser and end-to-end test exist.

## 8. Audit limitations

This audit inspected the current branch tree, core Domain and Storage contracts, SQLite migrations/repositories, main application services, HTTP/MCP entrypoints, configuration and representative tests. It is a source-level architectural audit, not a line-by-line security review or a fresh local execution of every test. Before Stage 1 code changes, review remaining helper files and test fixtures for reusable behavior and hidden dependencies.

## 9. Decision

**Stage 0 architecture baseline is now supplemented by this repository audit.** Stage 1 may begin on the same long-lived branch, but implementation should start with the clean Foundation packages and SQLite Core adapter—not with a compatibility layer around the existing application model.
