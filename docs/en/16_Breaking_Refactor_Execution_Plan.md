### Stage 2 — Core Memory Engine: first vertical slice implemented

- **Memory Lifecycle**: Create / Get / Update / Archive / Restore / Soft Delete.
- **Memory Operations**: Memory changes and the Operation Ledger commit in one transaction; request fingerprints detect reuse of one idempotency key by a different request.
- **Privacy**: Replays of deleted-memory operations return a content-free tombstone rather than exposing deleted content.
- **Memory Graph**: Relation create/query/idempotent replay; relations and operations commit atomically; relations cannot connect missing or deleted memories.
- **Retrieval**: SQLite FTS5 keyword recall, explicit Scope filtering, and configurable bounded graph expansion; every expanded neighbor is rechecked for Scope and lifecycle visibility.
- **Context Assembly**: A Context Bundle uses an injectable Token Estimator, applies a token budget, and reports EstimatedTokens / Truncated / MemoryIDs.
- **Architecture Tests**: Core production code is prevented from depending on the old app, SQLite Adapter, Agent, HTTP, MCP, Domain Policy, or Extension implementations.

Vector Retrieval, RRF multi-route fusion, a separate Reranker, relation-type policy, and Memory Merge remain open. Stage 2 as a whole is not complete.

### Stage 3 — Agent Adapter: foundation and first format Adapter implemented (E2E incomplete)

- **Adapter Contract**: Defines SessionRef, Cursor, RawRecord, ReadBatch, SessionEvent, SourceLocator, AgentAdapter, CheckpointStore, and EventProcessor.
- **Agent Runtime**: Discovers and syncs sessions incrementally, processing one RawRecord at a time. The cursor advances only after all events from that record succeed. If processing succeeds but checkpoint saving fails, stable EventIDs make replay safe.
- **Source Integrity**: Requires a stable Source Fingerprint; detects edits to the consumed source prefix, truncation, replacement, and non-advancing cursors.
- **SQLite Checkpoint Store**: Uses its own `adapter_schema_migrations` and `adapter_checkpoints` tables. It shares the SQLite file with Core but is not part of the Core Schema. Checkpoints contain no RawRecord payload or SessionEvent body.
- **Initial Pi Adapter**: Reads Pi Agent JSONL sessions incrementally; validates complete lines, uses an offset + SHA-256 prefix cursor, source fingerprint, and path boundary checks. The first Normalizer supports user/assistant text, tool results, compaction, branch summaries, and custom messages; it skips Thinking, image payloads, and tool-call arguments by default.
- **Tests**: Cover synthetic JSONL discovery, incremental append, incomplete trailing lines, prefix rewrite detection, maximum record size, text-block filtering, source locators, read-only behavior, and checkpoint recovery.

Boundary: This is an independent Adapter / Runtime / Checkpoint implementation validated with synthetic fixtures. The Pi Runtime is not yet wired into the Core Memory Orchestrator, and no end-to-end test against real local Session files has been completed. This is not yet a full production Pi Agent integration. Every other Agent still requires its own Adapter and format tests.

### Validation Status

- GitHub Actions for commit `84a8cef` passed `go test ./...`, `go test -race ./...`, and `go vet ./...`, including the Pi JSONL fixture tests.
- Subsequent commits add a bounded JSONL line reader and bilingual architecture updates; CI for the latest HEAD is running and must not be treated as passed until completed.
- The new Core is not yet wired into the HTTP/MCP runtime; the old runtime remains to be replaced.

### Next

1. Accept the latest HEAD complete CI result.
2. Define a Core EventProcessor / Memory Orchestrator so Adapter Events can flow through Domain Policy and Model Provider into Memory.
3. Complete Adapter → Runtime → Orchestrator → Core SQLite → Retrieval E2E tests with synthetic or sanitized Pi fixtures, then perform a read-only local verification against real sessions.
4. Complete remaining Stage 2 capabilities such as Vector/RRF/Reranking and relation policy.
5. Add Project Development and Emotional Companion Domain Policies over the same Core.
6. Implement independent Extensions and perform the HTTP/MCP runtime cutover last.
