### Stage 2 — Core Memory Engine: first vertical slice implemented

- **Memory Lifecycle**: Create / Get / Update / Archive / Restore / Soft Delete.
- **Memory Operations**: Memory changes and the Operation Ledger commit in one transaction; request fingerprints detect reuse of one idempotency key by a different request.
- **Privacy**: Replays of deleted-memory operations return a content-free tombstone rather than exposing deleted content.
- **Memory Graph**: Relation create/query/idempotent replay; relations and operations commit atomically; relations cannot connect missing or deleted memories.
- **Retrieval**: SQLite FTS5 keyword recall, explicit Scope filtering, and configurable bounded graph expansion; every expanded neighbor is rechecked for Scope and lifecycle visibility.
- **Context Assembly**: A Context Bundle uses an injectable Token Estimator, applies a token budget, and reports EstimatedTokens / Truncated / MemoryIDs.
- **Architecture Tests**: Core production code is prevented from depending on the old app, SQLite Adapter, Agent, HTTP, MCP, Domain Policy, or Extension implementations.

Vector Retrieval, RRF multi-route fusion, a separate Reranker, relation-type policy, and Memory Merge remain open. Stage 2 as a whole is not complete.

### Stage 3 — Agent Adapter: foundation and first Core integration implemented (real local verification incomplete)

- **Adapter Contract**: Defines SessionRef, Cursor, RawRecord, ReadBatch, SessionEvent, SourceLocator, AgentAdapter, CheckpointStore, and EventProcessor.
- **Agent Runtime**: Supports Discovery and incremental per-session/per-record sync. The cursor advances only after all events from a RawRecord succeed. Stable EventIDs make replay safe when Core processing succeeds but checkpoint saving fails.
- **Source Integrity**: Requires a stable Source Fingerprint; detects edits to the consumed prefix, truncation, replacement, non-advancing cursors, and mismatched Source Locators.
- **SQLite Checkpoint Store**: Uses independent `adapter_schema_migrations` and `adapter_checkpoints` tables. It shares the SQLite file with Core but is not Core-owned and stores no RawRecord payload or SessionEvent body.
- **Pi Adapter**: Reads Pi JSONL sessions read-only. Its cursor combines a byte offset with a SHA-256 prefix; it supports complete-line handling, maximum record size, source fingerprints, path-boundary checks, and source rewrite detection. The initial Normalizer supports user/assistant text, tool results, compaction, branch summaries, and custom messages; Thinking, image Base64, and tool-call arguments are excluded.
- **Memory Extractor**: Adds a narrow Core `MemoryExtractor` Port and an Anthropic/Flowrig-protocol Adapter. HTTP Stub tests cover structured input, JSON parsing, candidate validation, and invalid responses; no live model service is called.
- **Agent Event Processor**: Routes Unified Session Events through a Domain Policy and Memory Extractor, validates candidates, then calls the Core Memory Service. Candidates are deterministically normalized and use EventID + candidate index for idempotency keys.
- **Privacy Boundary**: workspace_path is used only to resolve Project Scope; it is not sent to the LLM or persisted in Memory Metadata. Provider free-form Metadata is not persisted by default. Raw Session text is not written to Core.
- **Synthetic E2E**: Pi JSONL → Runtime → Policy → Extractor → Core Memory Service → SQLite → FTS Retrieval, with Project / Companion policy, Scope, idempotent replay, and source-file read-only assertions.

Boundary: This E2E uses synthetic Pi JSONL fixtures and a fake extractor. Read-only verification against real local session files has not been performed; HTTP/MCP runtime cutover is also incomplete. Do not claim a full production integration.

### Stage 4 — Domain Policy: minimal policies and static registry implemented

- **Policy Contract**: Defines Name, ShouldProcess, ResolveScope, ExtractionGuidance, and ValidateCandidate.
- **Static Registry**: Explicitly registers Project Development and Emotional Companion. Duplicate names and unknown policies fail; no dynamic plugin loading.
- **Project Development**: Supports project_fact, decision, constraint, task, progress, bug, and lesson_learned; maps the generic workspace_path metadata to a Project ID and fails closed for unknown paths.
- **Emotional Companion**: Uses Personal Scope and initially processes direct user messages only, avoiding promotion of Assistant output or tool results into user facts. Supported types include user_preference, personal_context, relationship_context, important_event, experience, and goal.
- **Shared validation**: Both policies use the same Core Memory Service, SQLite Schema, Operation Ledger, and Retrieval Engine. Synthetic Pi E2E validates Scope isolation and Memory Type boundaries.

These policies are minimal runnable baselines. Complex multi-Agent Policy Routing, Policy versioning, and advanced type evolution remain open.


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
