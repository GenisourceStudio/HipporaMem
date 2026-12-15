> **Task-status source of truth:** See the [Master Implementation Backlog](17_Master_Implementation_Backlog.md). This execution plan maintains near-term stage order and implementation boundaries only.

### Stage 2 — Core Memory Engine: foundational capabilities and optional Vector path implemented (advanced ranking incomplete)

- **Memory Lifecycle**: Create / Get / Update / Archive / Restore / Soft Delete. Canonical Memory and Operation Ledger writes commit atomically; idempotency keys use request fingerprints.
- **Memory Graph**: Relation create/query/idempotent replay. Missing or deleted Memories cannot be new Relation endpoints.
- **FTS5 Retrieval**: Core SQLite triggers keep the FTS index in sync with canonical Memory writes; search requires explicit Visible Scopes.
- **Multi-route + RRF**: FTS5 is the default route. Optional routes use a Core Port and are fused by rank-based RRF, not incomparable raw scores; Scope and lifecycle are rechecked before fusion.
- **Graph Expansion**: Bounded depth and fan-out run after fusion; each neighbor is checked again for Scope and lifecycle visibility.
- **Context Bundle**: Injectable Token Estimator, Token Budget, Truncated flag, and selected Memory IDs.
- **Vector Ports / Adapters**: Core depends only on VectorEmbedder / VectorIndex / MemoryVectorIndexer Ports. Existing LexVec and Ollama providers are bridged into the new interfaces.
- **SQLite Vector Index**: Optional independent schema/migrations. It shares the database file with Core but owns its tables and lifecycle. Conditional upserts verify Memory UpdatedAt; search joins canonical Memory and checks revision, Scope, and lifecycle.
- **Online sync and rebuild**: Derived vectors update after the Core Memory transaction commits. Index failures do not roll back canonical Memory and can be retried using the same idempotency key. `RebuildVectorIndex` backfills active/archived Memories using stable ID pagination; current vectors are skipped, and stale snapshots cannot overwrite newer revisions.
- **Composition Root**: FTS5-only by default. Vector is enabled explicitly with `EmbeddingProvider=lexvec` or `EmbeddingProvider=ollama`, then fused by RRF. Ollama resolves its model manifest digest during startup.

Vector ANN / a dedicated vector database remain open. Stage 6.3.27 completes Entity/Tag/Recency Routes, Stage 6.3.28 completes source-aware Memory Merge, and Stage 6.3.29 completes Relation Type Policy. Stage 6.3.26 adds the optional Reranker Port and ranking integration; a concrete model adapter and live quality evaluation remain future work. Live Ollama service validation and large-scale retrieval-quality/performance benchmarks have not been completed; automated Vector Route validation uses a fake Embedder, SQLite, and CI.

### Stage 3 — Agent Adapter: foundation and first Core integration implemented (Pi Session read-only audit passed; full production pipeline remains incomplete)

- **Adapter Contract**: Defines SessionRef, Cursor, RawRecord, ReadBatch, SessionEvent, SourceLocator, AgentAdapter, CheckpointStore, and EventProcessor.
- **Agent Runtime**: Supports Discovery and incremental per-session/per-record sync. The cursor advances only after all events from a RawRecord succeed. Stable EventIDs make replay safe when Core processing succeeds but checkpoint saving fails.
- **Source Integrity**: Requires a stable Source Fingerprint; detects edits to the consumed prefix, truncation, replacement, non-advancing cursors, and mismatched Source Locators.
- **SQLite Checkpoint Store**: Uses independent `adapter_schema_migrations` and `adapter_checkpoints` tables. It shares the SQLite file with Core but is not Core-owned and stores no RawRecord payload or SessionEvent body.
- **Pi Adapter**: Reads Pi JSONL sessions read-only. Its cursor combines a byte offset with a SHA-256 prefix; it supports complete-line handling, maximum record size, source fingerprints, path-boundary checks, and source rewrite detection. The initial Normalizer supports user/assistant text, tool results, compaction, branch summaries, and custom messages; Thinking, image Base64, and tool-call arguments are excluded.
- **Memory Extractor**: Adds a narrow Core `MemoryExtractor` Port and an Anthropic/Flowrig-protocol Adapter. HTTP Stub tests cover structured input, JSON parsing, candidate validation, and invalid responses; no live model service is called.
- **Agent Event Processor**: Routes Unified Session Events through a Memory Extractor and Domain Policy; validated candidates are passed to the Core Memory Service. Candidates are normalized deterministically, and idempotency keys derive from the event identity and normalized candidate fingerprint rather than candidate-list position.
- **Routed Processor**: One Agent Runtime can select different Domain Policies for different sessions through a static Router. It supports AgentID, SessionID, and Workspace Path, selects the most-specific route, and fails closed on cross-policy ambiguity or no match.
- **Composition Root**: Adds `internal/bootstrap` to assemble Core SQLite, Agent Checkpoint Store, Pi Adapter, LLM Extractor, static Policy Router, and Agent Runtime. It exposes Open / Sync / Search / Close for the local Orchestrator.
- **Privacy Boundary**: workspace_path is used only for Project Scope and routing; it is not sent to the LLM or persisted in Memory Metadata. Pi SourceLocators use an opaque agent://pi/session/... URI; the real local file path is used only by the Adapter for read-only access and is not written to Memory SourceRef. Provider free-form Metadata is not persisted by default. Raw Session text is not written to Core.
- **Synthetic E2E**: Pi JSONL → Runtime → Policy → Extractor → Core Memory Service → SQLite → FTS Retrieval, validating Project / Companion policies, Scope, idempotent replay, and read-only source files. The Composition Root also has an HTTP Stub end-to-end test.

Boundary: E2E tests use synthetic Pi JSONL fixtures and Fake/Stub Extractors. The user has completed a read-only audit of the real `~/.pi/agent/sessions` directory on Mac (13 sessions, 2,771 raw records, 2,147 normalized events). This validates Discovery / Read / Normalize only, not live LLM extraction, Core writes, or the complete Retrieval pipeline. HTTP/MCP runtime cutover is also incomplete.

### Stage 4 — Domain Policy: minimal policies, static Registry, and Router implemented

- **Policy Contract**: Defines Name, ShouldProcess, ResolveScope, ExtractionGuidance, and ValidateCandidate.
- **Static Registry**: Explicitly registers Project Development and Emotional Companion. Duplicate names and unknown policies fail; no dynamic plugin loading.
- **Static Router**: Uses AgentID, SessionID, and Workspace Path conditions; the most-specific rule wins. Same-specificity matches across different policies are ambiguous; overlapping rules targeting the same policy are allowed. Unmatched sessions fail closed.
- **Project Development**: Supports project_fact, decision, constraint, task, progress, bug, and lesson_learned; maps generic workspace_path metadata to a Project ID and rejects unknown paths.
- **Emotional Companion**: Uses Personal Scope and initially processes direct user messages only, avoiding promotion of Assistant output or tool results into user facts. Types include user_preference, personal_context, relationship_context, important_event, experience, and goal.
- **Shared Validation**: Both policies share the same Core Memory Service, SQLite Schema, Operation Ledger, and Retrieval Engine. Synthetic Pi E2E and same-Agent multi-domain route tests validate Scope isolation and Memory Type boundaries.

Both policies are minimal runnable baselines. Complex multi-Agent routing, Policy versioning, and advanced type evolution remain open.

### Composition Root

`internal/bootstrap` is the local application's composition root, not a new Domain layer. It wires concrete Adapters, Core Application services, and the static Policy Router into a local Orchestrator. It currently assembles only the Pi Adapter; adding another Agent requires its own Adapter and explicit registration.

### Validation Status

- GitHub Actions for commit `00bc41f` passed `go test ./...`, `go test -race ./...`, and `go vet ./...`, including Pi JSONL, static Policy Registry, two-domain E2E, and privacy-boundary tests.
- Subsequent commits add static multi-domain routing, candidate-fingerprint idempotency, the Composition Root, and an HTTP Stub end-to-end test. CI for the latest HEAD is running and must pass before acceptance.
- PR #29 remains open and unmerged; master has not been changed in this step.
- The new Core MCP is connected to the Core Application API through the separate `cmd/hippora-core-mcp` entry point. Stage 6.3.20 marks `cmd/hippora-mcp` deprecated while retaining it for a compatibility window. The MCP tool contracts and SQLite databases remain separate; there is no automatic tool mapping or legacy-schema migration. HTTP runtime cutover remains incomplete.

### Stage 6.3.20 — MCP Runtime Cutover and Legacy Compatibility Boundary

- `cmd/hippora-core-mcp` is the canonical new Core MCP entry point; `cmd/hippora-mcp` remains available as a legacy compatibility entry point and emits a deprecation warning to stderr at startup.
- Legacy event ingestion / LLM extraction / Worker capabilities are not one-to-one replacements for the new Core Memory tools. The databases remain separate; there is no automatic dual-write, proxy, tool mapping, or data migration.
- Removing the legacy command requires a separate breaking-change stage with real-client migration, replacement plans for required legacy capabilities, reference inventory, and CI acceptance.
- See `docs/en/68_Core_MCP_Runtime_Cutover_Stage_6_3_20.md`.

### Stage 6.3.21 — Core / Legacy SQLite Storage Isolation Guard

- Adds `config.ValidateCoreDatabaseIsolation`; Core HTTP / MCP entry points reject `storage.db_path` and `core_server.db_path` when they identify the same file, before opening Core SQLite.
- The check covers normalized paths, symlinks, hard links, and SQLite `file:` URI aliases while avoiding false positives for in-memory databases.
- Conflicts fail closed; MCP stdout remains protocol-clean and no Core database is created or migrated.
- See `docs/en/69_Core_Legacy_SQLite_Storage_Isolation_Stage_6_3_21.md`.

### Stage 6.3.22 — Core MCP Configuration and Credential Loading Hardening

- Credential Registry reads require a private directory / file, no-follow file opening, bounded size, and strict structural validation; duplicate subjects are rejected.
- Core MCP accepts tokens only through `HIPPORA_AGENT_TOKEN`, rejecting whitespace tokens and command-line token arguments.
- The Credential Registry is loaded as a process-start snapshot; restart after rotation / revocation.
- See `docs/en/70_Core_MCP_Credential_Loading_Hardening_Stage_6_3_22.md`.

### Stage 6.3.23 — Core MCP Credential Runtime Refresh and Revocation Semantics

- Core MCP keeps `HIPPORA_AGENT_TOKEN` fixed per process and atomically refreshes the Credential Registry authorization snapshot every second.
- After Registry rotation / revocation, the old Token is rejected after the next refresh; the host must update the environment and restart that Agent MCP child process to adopt the new Token.
- A failed Registry refresh clears the active snapshot and fails closed; authorization recovers automatically when a valid Registry returns. Already-authorized in-flight calls are not interrupted.
- See `docs/en/71_Core_MCP_Credential_Runtime_Refresh_Stage_6_3_23.md`.

### Stage 6.3.24 — Core HTTP Credential Runtime Refresh and Revocation Semantics

- Core HTTP validates the Registry at startup, then atomically refreshes its authorization snapshot every second; invalid startup credentials abort before Core SQLite is opened.
- After token rotation, the old token is rejected after the next refresh, and the new token can be used directly without restarting the HTTP Runtime.
- An invalid Registry clears the snapshot and fails closed; a valid Registry restores authorization automatically. Close cancels and joins the refresh loop before closing SQLite.
- See `docs/en/72_Core_HTTP_Credential_Runtime_Refresh_Stage_6_3_24.md`.

### Stage 6.3.25 — Local Read-only Pi Session Audit Entry Point

- Added `cmd/hippora-pi-audit`, defaulting to `~/.pi/agent/sessions` with explicit directory and batch-size options.
- Uses only Pi Adapter Discovery / Read / Normalize; does not start Core, SQLite, Checkpoint Store, or an LLM and makes no network requests.
- Emits aggregate counts only; Session IDs, absolute paths, workspace paths, and message bodies are never printed. Underlying errors are suppressed to protect local data.
- CI uses synthetic temporary JSONL fixtures to verify batched reads, event normalization, and unchanged source files. The user has completed the real-directory read-only audit on Mac: 13 sessions, 2,771 records, and 2,147 normalized events. This does not validate live extraction or Core writes.
- See `docs/en/73_Pi_Session_Local_Readonly_Audit_Stage_6_3_25.md`.

### Stage 6.3.26 — Optional Reranker Port and Retrieval Ranking Integration

- Adds the Core `ports.MemoryReranker` contract. It receives the query and candidate Memories already checked against Scope / lifecycle visibility, and returns an ordered list of candidate Memory IDs.
- Reranking runs after multi-route RRF and bounded graph expansion, before final TopK truncation and Context Bundle assembly. When enabled, CandidateLimit bounds the direct recall pool.
- The output must be a complete permutation of candidate IDs with no duplicates. Unknown, duplicate, or omitted IDs and model errors fail explicitly; the service does not silently fall back or alter the candidate set.
- Without a configured reranker, the existing deterministic score ordering is unchanged. No concrete model or network dependency is introduced.
- Tests cover ranking order, TopK / Context order, preservation of route provenance, invalid permutations, and error propagation.

### Stage 6.3.27 — Entity / Tag / Recency Retrieval Routes

- Adds Entity, Tag, and Recency routes through the common MemorySearchRoute contract and rank-based RRF; incomparable route-specific scores are not introduced.
- SQLite facet search uses JSON1 for case-insensitive substring matching against entity / tag values. Recency sorts by LastAccessedAt and falls back to UpdatedAt for never-accessed Memories.
- Facet queries enforce VisibleScopes and Active / optionally Archived lifecycle status in SQL; Core repeats Scope / lifecycle checks before fusion. Deleted Memories are always excluded.
- The local Orchestrator enables all three metadata routes by default. The Vector Route remains configuration-gated. Route provenance is retained in RetrievalItem.MatchedRoutes.
- Tests cover Entity / Tag matching, Recency ordering, Scope isolation, the Archived switch, RRF fusion, and route provenance.

### Stage 6.3.28 — Source-aware Memory Merge

- Adds Memory.SourceRefs while retaining SourceRef as the primary source; Core SQLite schema v4 persists the full source set and backfills existing source_ref values.
- Merge aggregates sources in stable target-ID order with de-duplication. The survivor keeps its original primary source, and archived Memories retain their own source sets.
- Reads all incoming and outgoing edges before writes and computes the rewire plan. Endpoints referencing any merge target are redirected to the survivor; internal self-loops are removed.
- Edges collapsing to the same directed endpoints / type require equal weights and non-conflicting metadata values. Compatible metadata is combined and the earliest relation is retained deterministically. Conflicts persist a needs_review decision without changing Memories or relations.
- Survivor update, duplicate archival, relation replacement, source preservation, and Operation Ledger append commit in one transaction. Applied and NeedsReview results support idempotent replay.
- Semantic fact conflicts remain the Planner's responsibility through the explicit Conflict action; Core detects revision, Scope / lifecycle, and deterministic graph-rewrite conflicts only.
- See docs/en/76_Memory_Merge_Stage_6_3_28.md.

### Stage 6.3.29 — Relation Type Policy

- Adds a static Relation Type Policy registry that centrally defines direction, graph traversal mode, legal weight range, and recommended default weight for all seven relation types.
- supports / contradicts / refines / derived_from / related_to discover neighbors both ways; supersedes preserves From → To replacement semantics but allows reverse discovery from To to From only; duplicates is excluded from Graph Expansion.
- Every type keeps the [0,1] weight range. Zero-weight relations are stored but do not participate in graph traversal. Recommended defaults never overwrite explicit values.
- Symmetric types normalize endpoints by Memory ID lexical order. Directed relations preserve From / To. Relation Service canonicalizes symmetric endpoints before its idempotency fingerprint.
- Relation Repository, Consolidation validation, Merge rewiring, and Graph Expansion share the policy definition; unknown relation types fail closed.
- See docs/en/77_Relation_Type_Policy_Stage_6_3_29.md.

### Stage 6.3.30 — Vector ANN Evaluation Baseline and Acceptance Gate

- Adds an exact SQLite Vector Route Go benchmark for 1k / 5k / 10k Memories using a deterministic 128-dimensional fixture without contacting a real model service.
- Defines Recall@K / MRR / NDCG evaluation against exact ground truth; Scope / lifecycle isolation, model namespaces, revision consistency, historical rebuild, and failure recovery are mandatory admission gates.
- Records the candidate boundaries for sqlite-vec, SQLite Vec1, pure-Go HNSW, USearch, and Qdrant. This stage adds no ANN dependency and makes no live Ollama or production-performance claim.
- Provisional gate: at 100k vectors, ANN Query p95 must improve by at least 2x, while Recall@10 is at least 0.95 and Scope / lifecycle leakage remains zero.
- See docs/en/78_Vector_ANN_Evaluation_Stage_6_3_30.md.

### Stage 6.3.31 — Pure-Go HNSW ANN Prototype

- Adds an optional pure-Go HNSW Adapter while retaining SQLite Vector Index as the durable source of rebuildable vector snapshots.
- Partitions graphs by Model ID, Scope, and Active / Archived; Core rechecks canonical revision / Scope / lifecycle for ANN candidates.
- Rebuilds graphs from SQLite payloads without re-embedding; read/write locks protect graph mutation and search.
- Adds exact / HNSW comparison benchmarks and synthetic Recall@10 tests. The default path is unchanged; no live Ollama / M2 Pro HNSW acceptance is claimed.
- See docs/en/79_Pure_Go_HNSW_Prototype_Stage_6_3_31.md.

### Stage 6.3.32 — Live Ollama + HNSW Retrieval Evaluation

- Moves the Ollama Embedding Adapter to the official native `POST /api/embed` endpoint while retaining Manifest Digest verification and rejecting mismatched response models or multi-vector responses for one input.
- Adds `SearchWithVector` to Vector Route so Exact / HNSW share one Query Embedding and Embedding / index latency are measured separately.
- Adds read-only SQLite Vector Index opening and vector counts; adds `cmd/eval-vector-ann` to rebuild HNSW from an existing database and compare it with Exact retrieval.
- Reports labeled MRR / Recall@K / NDCG, HNSW against Exact ground truth, query latency distributions, HNSW rebuild time, Go Heap, and MaxRSS.
- The CLI does not backfill or mutate Memory / Vector data. CI uses a native API stub and does not constitute live Ollama performance acceptance.
- See docs/en/80_Live_Ollama_HNSW_Evaluation_Stage_6_3_32.md.

### Stage 6.3.33 — Local Pi Workspace Bootstrap and Ollama Vector Initialization

- Adds `cmd/hippora-bootstrap`: read-only `audit` by default, explicit `sync` for LLM extraction / Core Memory writes / Ollama Vector initialization, and read-only `status` for Core / Scope / Vector counts.
- Pi Adapter supports an optional exact Workspace allowlist; Bootstrap passes the allowlist, batch size, and per-record size limit to the Adapter. Discovery behavior is unchanged when no allowlist is configured.
- The CLI processes only explicitly selected workspaces through the Project Development Policy and the supplied Project Scope. It does not discover other workspaces by default and does not enable a Companion fallback.
- Before opening the database, Sync completes a read-only audit and validates the token. It then catches up selected sessions in checkpointed batches and runs a historical Vector rebuild.
- The default Core path is `~/.hippora/core.db`, isolated from the legacy Runtime database. There is no migration, copy, or modification of legacy data. Raw Pi Session bodies are not persisted; eligible selected event text is sent to the configured LLM Gateway for extraction.
- CI covers workspace isolation, audit-output privacy, and database non-creation when the token is missing. No live FlowRig / Ollama integration or local ANN evaluation is claimed.
- See `docs/en/81_Local_Pi_Workspace_Bootstrap_Stage_6_3_33.md`.

### Next

1. From the HipporaMem repository on the target Mac, run `hippora-bootstrap -action audit` to confirm the Workspace / Session scope; explicitly run `-action sync`, then verify Memory and Ollama Vector counts with `-action status`.
2. Run `cmd/eval-vector-ann` with live Ollama against the new Core database across one / multiple Scopes, Active-only / IncludeArchived, and 10k / 50k / 100k corpora; decide on default-path adoption against the Stage 6.3.30 gates.
3. Implement the independent Extension Contract / Registry and the first optional Extension.
4. Complete HTTP Runtime Cutover separately. Remove the legacy MCP entry point only after the compatibility window, client / legacy-capability migration acceptance, and a separately approved breaking-change stage.
