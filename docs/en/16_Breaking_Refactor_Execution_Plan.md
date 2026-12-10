## 14. Current Execution Status

### Stage 0 — Repository Audit & Blueprint: complete

- Audited the current refactor branch's main directories, call paths, SQLite schema, Storage Ports, HTTP/MCP entrypoints, and representative tests.
- Added the bilingual [Repository Audit & Module Disposition report](20_Repository_Audit_And_Module_Disposition.md).
- PR #29 remains the single refactor PR. All stages continue on `refactor/breaking-cognitive-core`.

### Stage 1 — Foundation Reconstruction: Core infrastructure implemented

- Added independent `internal/core/domain` types for Memory, Scope, MemoryRelation, and MemoryOperation.
- Added `internal/core/ports` contracts for repositories, UnitOfWork, Transaction, MigrationRunner, and CoreStorage.
- Added an independent `internal/adapters/sqlitecore`; it does not reuse the prototype SQLite Store.
- Core schema: `memories`, `memory_relations`, `memory_operations`, `memory_fts`, and migration metadata.
- SQLite uses WAL, Foreign Keys, and Busy Timeout; local database files are restricted to mode `0600`.
- Write transactions use `BEGIN IMMEDIATE` to avoid deferred-transaction read-to-write lock-upgrade failures under concurrent writers.
- FTS5 is kept consistent with Memory create/update/delete through SQLite triggers in the same transaction.
- Recognized prototype databases are rejected. No old-schema compatibility or old-data migration is provided; the Core schema itself uses versioned migrations.
- Tests cover transaction rollback, idempotent operations, prototype DB rejection, v1-to-v2 migration, concurrent writes, file permissions, FTS consistency, and Core schema ownership.

### Stage 2 — Core Memory Engine: first vertical slice implemented

- **Memory Lifecycle**: Create / Get / Update / Archive / Restore / Soft Delete.
- **Memory Operations**: Memory changes and the Operation Ledger commit in one transaction; request fingerprints detect reuse of one idempotency key by a different request.
- **Privacy**: Replays of deleted-memory operations return a content-free tombstone rather than exposing deleted content.
- **Memory Graph**: Relation create/query/idempotent replay; relations and operations commit atomically; relations cannot connect missing or deleted memories.
- **Retrieval**: SQLite FTS5 keyword recall, explicit Scope filtering, and configurable bounded graph expansion; every expanded neighbor is rechecked for Scope and lifecycle visibility.
- **Architecture Tests**: Core production code is prevented from depending on the old app, SQLite Adapter, Agent, HTTP, MCP, Domain Policy, or Extension implementations.

The current Retrieval implementation is an initial verifiable slice. Vector Retrieval, multi-route RRF, a separate Reranker, relation-type policy, and token-budget Context Assembly are not complete; Stage 2 as a whole is not yet complete.

### Validation Status

- GitHub Actions for commit `62d4267` passed `go test ./...`, `go test -race ./...`, and `go vet ./...`.
- Subsequent changes add v1-to-v2 migration, Operation integrity, deleted-replay privacy, and Architecture/Schema Boundary tests. CI for the latest HEAD is running; it must not be treated as passed until completed.
- The new Core is not yet wired into the HTTP/MCP runtime; the old runtime remains to be replaced.
- A real Agent Session Discovery / Reader / Parser / Normalizer / Checkpoint implementation does not exist yet.

### Next

1. Accept the Migration, Operation, and Architecture Boundary tests against the latest HEAD CI result.
2. Complete Memory Merge / lifecycle edge cases, retrieval scoring, and Context Assembly.
3. Freeze the Agent Adapter Contract, then implement the first real Agent Session Adapter.
4. Add Project Development and Emotional Companion Domain Policies over the same Core.
5. Implement independent Extensions and perform the HTTP/MCP runtime cutover last.
