# HipporaMem — Breaking Refactor Execution Plan

**Status:** Execution baseline  
**Strategy:** Audit first, freeze contracts, replace in stages; do not incrementally stack changes on the legacy architecture  
**Refactor branch:** refactor/breaking-cognitive-core

## 1. Execution Principles

1. The target architecture takes precedence over legacy internals; no compatibility promise is made for old APIs or schemas.
2. Complete Stage 0 audit and blueprint before large-scale code replacement.
3. Keep each stage buildable, testable, and reviewable to localize regressions.
4. Reuse proven algorithms, fixtures, and decoupled implementations where appropriate; do not rewrite for novelty alone.
5. No legacy database migration is required. The refactored version must clearly document initialization and backup requirements.
6. First validate Core + one real Agent Adapter + two Domain Policies; defer full Extension features.
7. Never commit real user sessions or local memory databases.

## 2. Stage Overview

| Stage | Goal | Main deliverables |
|---|---|---|
| 0 | Repository Audit & Blueprint | current baseline, dependency map, disposition matrix, interface and schema proposals |
| 1 | Foundation Reconstruction | new package boundaries, Core Domain, Ports, SQLite Adapter, migrations |
| 2 | Core Memory Engine | lifecycle, graph, operations, FTS5, baseline retrieval |
| 3 | Agent Adapter | Reader, Parser, Normalizer, Checkpoint, idempotent synchronization |
| 4 | Domain Policy | policy contract, registry, Project and Companion policies |
| 5 | Extensions Framework | independent Extension contract, registry, schema lifecycle |
| 6 | Interfaces & E2E | HTTP, MCP, end-to-end tests, docs, release checklist |

## 3. Stage 0 — Repository Audit & Blueprint

### Work
- Record default branch, HEAD SHA, Go version, repository tree, CI, and test status.
- Audit actual call paths for Memory, Entity, Relation, Version, Source, Event, Job, Retrieval, SQLite, HTTP, MCP, and Worker.
- Compare implementation to target architecture; identify coupling, duplication, reusable algorithms, and tests.
- Propose/freeze responsibilities and contracts for Core Domain, Ports, Agent Adapter, Unified Event, Domain Policy, and Extensions.
- Define ownership for Core, Checkpoint, and Extension schemas.
- Assess Scope, security, privacy, idempotency, file rotation, and SQLite concurrency.
- Classify each legacy module as KEEP / REWRITE / SPLIT / MERGE / REMOVE / MOVE TO EXTENSION.

### Deliverables
- Repository Audit Report
- Target Architecture Blueprint
- Old-to-New Module Mapping
- Core Schema Proposal
- Interface Contract Proposal
- Risk Register
- Stage 1 Task Breakdown

### Acceptance
- Audit is based on the current HEAD, not historical notes or screenshots.
- Every target module has one clear responsibility and dependency direction.
- Unresolved items are explicitly marked; assumptions are not presented as facts.
- Stage 1 is decomposed into small, testable PRs.

## 4. Stage 1 — Foundation Reconstruction

### Work
- Establish the new package boundaries.
- Define pure domain types: Memory, MemoryRelation, MemoryOperation, Scope, etc.
- Define Storage Ports and UnitOfWork.
- Implement SQLite Adapter, WAL configuration, and Migration Runner.
- Create the minimal Core schema: memories, memory_relations, memory_operations, memory_fts.
- Add architecture tests preventing Core from importing SQLite drivers.

### Acceptance
- Core Domain has no database or external SDK dependency.
- SQLite Repository CRUD and transaction tests pass.
- FTS updates and deletion remain consistent.
- Migrations are versioned and verifiable from an empty database.
- `go test ./...` and `go vet ./...` pass.

## 5. Stage 2 — Core Memory Engine

### Work
- Implement Memory Create / Get / Update / Merge / Soft Delete.
- Implement relation creation, lookup, and deletion constraints.
- Implement idempotent Memory Operation records.
- Implement importance, confidence, access statistics, and lifecycle policies.
- Implement FTS5 Keyword Retrieval.
- Implement RRF fusion and bounded Graph Expansion.
- Define ModelProvider and EmbeddingProvider; reuse existing vector capabilities only where validated.
- Implement Scope filtering and Context Assembly.

### Acceptance
- Repeated execution with the same idempotency key does not create duplicate Memory.
- Deleted memories cannot reappear through FTS, vector, or graph expansion.
- Cross-Scope queries do not leak data.
- Retrieval degrades gracefully without an Embedding Provider.
- Unit tests cover lifecycle and retrieval boundaries.

## 6. Stage 3 — Agent Adapter & Unified Event

### Work
- Define Adapter Contract, SessionRef, Cursor, RawRecord, SessionEvent, and SourceLocator.
- Implement Discovery / Reader / Parser / Normalizer / Runtime.
- Implement CheckpointStore and source fingerprints.
- Select the first real Agent Adapter based on format stability and availability of test fixtures.
- Test append-only writes, duplicate reads, truncation, rotation, malformed records, and permission errors.
- Ensure Raw Sessions are read-only and are not copied into HipporaMem.

### Acceptance
- Incremental reads from a real Session source produce normalized events.
- Replaying the same source event does not duplicate Memory.
- If Core succeeds but Checkpoint update fails, retry is safe.
- Source rewrites/rotation do not silently skip data.
- Logs and database do not contain complete raw conversation bodies.

## 7. Stage 4 — Domain Policy

### Work
- Define MemoryType, ExtractionPolicy, RelationPolicy, and RetrievalPolicy.
- Build a static Policy Registry and default policy.
- Implement Project Development Policy.
- Implement Emotional Companion Policy.
- Create independent domain fixtures and expected-memory assertions.
- Verify that the same event input produces different candidates under different policies while persisting through the same Core Model.

### Acceptance
- Both policies run without changing Core code.
- Policies do not access databases, filesystems, or Agent Parsers directly.
- Domain relation types are declared by policies; Core handles generic persistence and traversal.
- Missing or invalid policies fail explicitly.

## 8. Stage 5 — Extensions Framework

### Work
- Define Extension Contract, Registry, manifest/metadata, and lifecycle.
- Define independent migration namespaces.
- Add enable/disable configuration and dependency validation.
- Implement one minimal example Extension to prove isolation.
- Schedule Evidence, Versioning, Notes/Wiki, and Dreaming separately rather than implementing them all at once.

### Acceptance
- Core starts normally with every Extension disabled.
- Enabling one Extension does not alter Core schema.
- Extension migrations run and validate independently.
- Extension initialization/shutdown failures do not break basic Core Memory operations.
- No dynamic Go plugin loading is used.

## 9. Stage 6 — HTTP / MCP / E2E

### Work
- Rewrite HTTP handlers against the new Application API.
- Make MCP Tools call the same Application Use Cases.
- Verify consistent Scope and error semantics across API and MCP.
- Complete end-to-end tests: Agent → Event → Policy → Core → SQLite → Retrieval.
- Update README, example configuration, deployment and security guidance, and bilingual docs.
- Remove legacy code and schemas only after their disposition is confirmed.

### Acceptance
- HTTP and MCP share application services and do not duplicate business logic.
- Local startup, shutdown, restart, and database recovery are verifiable.
- E2E covers both Domain Policies and at least one Agent Adapter.
- CI includes Unit, Integration, Race, Vet, and Architecture Tests.
- Release notes clearly describe breaking changes and old database incompatibility.

## 10. Test Matrix

| Area | Required scenarios |
|---|---|
| Core Domain | create, update, merge, delete, decay, relation constraints |
| Storage | transaction rollback, WAL, concurrent reads/writes, migrations, FTS consistency |
| Idempotency | duplicate events, duplicate operations, checkpoint retries |
| Agent Adapter | incremental read, truncation, rotation, malformed records, permission changes |
| Domain Policy | Project / Companion output differences and shared Core |
| Extensions | independent enable/disable, migration isolation, startup without extensions |
| Retrieval | FTS, RRF, graph expansion, Scope, deleted-record filtering |
| Interfaces | HTTP/MCP consistency, error mapping, context filtering |
| Privacy | no Raw Session copies, redacted logs, minimal locators |

## 11. Suggested PR Breakdown

- PR 0: Stage 0 Audit & Architecture Blueprint (documentation and audit; no production code changes).
- PR 1: Foundation — Core Domain / Ports / SQLite Adapter.
- PR 2: Core Memory Lifecycle / Graph / Operations.
- PR 3: FTS5 / Retrieval / RRF / Graph Expansion.
- PR 4: Agent Adapter Contract / Runtime / Checkpoint.
- PR 5: First Agent Adapter and end-to-end synchronization.
- PR 6: Domain Policy Contract + Project Policy.
- PR 7: Companion Policy + dual-domain validation.
- PR 8: Extension Framework.
- PR 9: HTTP / MCP re-integration, legacy cleanup, and release documentation.

Keep each PR buildable, testable, and reviewable. Split further when needed; do not combine unrelated changes just to preserve numbering.

## 12. Risks and Mitigations

| Risk | Mitigation |
|---|---|
| Legacy responsibilities overlap | Audit call paths in Stage 0; do not migrate mechanically by filename |
| Checkpoint and Memory are not atomic | Stable source keys, idempotent Operations, replay tests |
| Agent file formats change | Versioned parsers, fingerprint detection, malformed-record isolation |
| SQLite write contention | Single-writer strategy, short transactions, busy timeout, load tests |
| Domain Policy grows too large | Policies express rules; model calls and persistence remain in Runtime/Core |
| Extensions invade Core | Independent schemas, public APIs, architecture tests |
| Retrieval quality | Independent evaluation sets and explainable retrieval traces |
| Privacy leakage | No durable Raw Events by default, redacted logs, minimal locators |

## 13. Definition of Done

The refactor is complete only when:
- Core runs independently of Agent Adapters, Domain Policies, and Extensions.
- At least one Agent Adapter incrementally reads a real Session source.
- Unified Events exist only in memory.
- Project and Companion policies share Core.
- Extensions can be independently enabled/disabled and Core works without them.
- Storage Port is decoupled from SQLite Adapter.
- Retrieval and Scope filtering pass tests.
- HTTP / MCP use the same Application API.
- CI and bilingual documentation are complete.
- Breaking changes, database reinitialization, and backup guidance are clear.

## 14. Current Execution Status

This PR delivers the Stage 0 architecture and execution baseline documents. It does not mean the repository code audit is complete, and it does not mean production code has already been refactored.

Next: perform the full Repository Audit against the current repository HEAD, complete the module disposition matrix and executable Stage 1 tasks, then begin code changes.
