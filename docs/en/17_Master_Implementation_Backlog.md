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
| PIPE-001 | Fix Extraction JSON Decoder | Implemented; verified by real Sync (local evidence) | Extractor | Accept entity array/object forms; reject invalid structures; create no invalid Memory |
| PIPE-002 | Harden Extraction Schema and candidate validation | Implemented; verified by real Sync (local evidence) | PIPE-001 | Tests for missing fields, wrong types, empty candidates, extra fields, truncated responses |
| PIPE-003 | Live Pi Workspace Sync | Live acceptance passed | PIPE-001/002 | Real sessions reach Core with correct Scope; source files remain read-only |
| PIPE-004 | Checkpoint resume | Live acceptance passed | PIPE-003 | No lost events, duplicates, or skipped unfinished records after interruption |
| PIPE-005 | Core data/provenance audit | Live acceptance passed | PIPE-003 | Verify counts, types, Scope, SourceRef, idempotency, and privacy |
| PIPE-006 | Ollama Vector initialization/rebuild | Live acceptance passed | PIPE-003/005 | Namespace/Digest, count, dimensions, and revisions match; rebuild recovers |
| PIPE-007 | Full Bootstrap E2E | Live acceptance passed | PIPE-003..006 | audit/status/sync/search passes with environment and limitations recorded |

**Live Sync evidence (local measurement, 2026-12-15/16):** The user-authorized three Pi Workspaces (`/Users/dingdongdong/Workspace/AI-APP/mao-xiao-mi`, `/Users/dingdongdong/Workspace/AI-APP/trade-ai-assistant-plugin`, `/Users/dingdongdong/Workspace/AI-APP/web3-agent`) audited 13 Sessions / 2,771 Records / 2,147 Events. After repeated interruption recovery, `~/.hippora/core.db` contains 4,334 active Memories, 4,334 applied `memory_created` Operations, 4,334 `memory_fts` rows, and 4,334 Ollama vectors; all 13 Checkpoints have a cursor and fingerprint. All 4,334 are `project:hipporamem` and `project_development`: project_fact 1593, decision 758, progress 670, constraint 515, task 406, bug 260, lesson_learned 132. Every SourceRef/SourceRefs is `agent://pi/session/...`, with no workspace path or token leak; zero vector revision mismatch, zero empty content, zero missing Operation target. A subsequent Sync returned `records=0 events=0` and `indexed=0 already_current_or_skipped=4334`, with Memory/Operation counts unchanged, proving checkpoint replay idempotency. Real FTS5 and real Ollama Vector queries returned non-empty results and zero wrong-Scope items.

**Contracts exposed and fixed in this live run:** Project/Companion ExtractionGuidance now lists exactly allowed types (Providers previously produced `project_goal`/`project`/`risk`/`fact`, correctly rejected by Policy); optional non-persisted Provider metadata may contain objects/arrays without becoming durable metadata; `-max-candidates` (default 20, 40 used in the run) and `-extraction-max-tokens` (default 4096, 8192 used) are explicitly configurable; truncation diagnostics report `stop_reason` and output tokens while still refusing truncated writes; transient invalid Provider JSON kept the Checkpoint and the same event was retried. Local `go test ./...`, relevant `go test -race`, `go vet ./...`, and formatting pass; independent CI is not claimed.

**Human-labeled set v2 supplement (user-confirmed, 2026-12-16, local read-only):** User confirmed 5 miss-query candidate supplements (draft-01 5, draft-14 2, draft-11 3, draft-24 3; 13 added relevant IDs; 38 total). Re-ran `eval-vector-ann` on `retrieval-query-set.human-reviewed-v2.jsonl` (fingerprint 5d4c313c…; report `vector-ann-report.human-reviewed-v2.json`): Exact Recall@10=0.8267 / MRR=0.549 / NDCG@10=0.614; HNSW Recall@10=0.7467 / MRR=0.489 / NDCG@10=0.549; HNSW vs Exact ground truth Recall@10=0.98. **Still below the ≥0.95 admission line, HNSW stays non-default.** Remaining true weak spots: draft-11/20/24.

**Human-reviewed evaluation (2026-12-16, local read-only):** The user individually reviewed and confirmed 25 query→relevant_memory_ids pairs (`~/.hippora/evaluation/retrieval-query-set.human-reviewed-v1.jsonl`, dataset_kind=human_curated, fingerprint 607d3aa3…). Against 4,334 real vectors, project:hipporamem, TopK=10, HNSW M=16/EfSearch=128, `cmd/eval-vector-ann` reported (`~/.hippora/evaluation/vector-ann-report.human-reviewed-v1.json`): Exact Recall@10=0.80 / MRR=0.534 / NDCG@10=0.599; HNSW Recall@10=0.72 / MRR=0.474 / NDCG@10=0.534 (HNSW vs Exact ground truth Recall@10=0.98, MRR=1.0); p95 search 348.96ms → 3.52ms; HNSW cold rebuild 10.18s, heap_alloc delta ~65MB, MaxRSS 155MB. **Conclusion: HNSW Recall@10 0.72 is below the ≥0.95 admission threshold, so HNSW remains non-default;** 25 queries is a small sample and not a full admission decision. A real baseline is now reported, but RET-002's labeled set remains small, and RET-005/009 are unmet.
**Still pending:** PIPE-007 audit/status/sync/search ran successfully on real data, but a real quality-labeled query set and HNSW admission (RET-002/005/009) are still missing. No semantic-retrieval quality claim is made. HNSW remains non-default; the local synthetic-vector baseline below is not quality acceptance for this real data.

**RET-005 admission review (not live acceptance):** A targeted local synthetic-vector probe confirmed that the current HNSW candidate set depends on search width and the requested Limit. With low `EfSearch` / small `M` and deterministic layouts, Exact TopK and HNSW TopK differed, and the Exact/HNSW `Limit` arguments cannot be treated as the same candidate-coverage contract. This does not demonstrate a Scope leakage; it also does not close live labeled-set evaluation. Use shared parameters, isolation checks, and a sufficiently wide evaluation candidate pool. Until thresholds pass, keep FTS5 and Exact Vector as the default paths and do not switch the default index.

**RET-005 miss diagnosis (2026-12-16, read-only):** Per-query Exact rank replay: 20/25 in top 10; misses are draft-01 (rank 25), draft-14 (17), draft-24 (62), draft-20 (145), draft-11 (561). draft-01/14 were narrow labels (5/2 near-duplicate answers existed, some in top10) — user-confirmed supplements lifted v2 Exact Recall@10 to 0.8267. The rest (draft-11/20/24) are real misses: keyword-style rewrites of the query lift draft-20 and draft-24 to rank 1; draft-11 stays outside top 10 (short Memory; Chinese terms `灰度`/`单笔上限` not matched by the FTS5 tokenizer). Concluded semantic gap, not a Scope leak.

**LoCoMo-on-Core evidence-recall harness (new, 2026-12-16):** Added `internal/eval/locomocore` adapter + `cmd/eval-locomo-core` CLI: seeds LoCoMo turns into Core `MemoryService` (Scope=project:<sample_id>, Metadata carries dia_id), then measures evidence recall via Core `RetrievalService` (unlabeled; adversarial skipped). Real 10 conversations / 1,536 questions at TopK=10: FTS5-only evidence recall 0.4242 (complete 0.4844); with Ollama nomic-embed-text Vector Route 0.5134 (complete 0.5618). Per-category (vector): single_hop 0.6886 / temporal 0.6907 / multi_hop 0.3190 / open_domain 0.2550. This is the Core-pipeline LoCoMo evidence recall (not the legacy rerank definition, not QA accuracy; no Answer/Judge).

**LoCoMo-on-Core QA accuracy (2026-12-16, conv-30 single conversation, 81 questions):** Added `locomocore.EvaluateQA` (Core retrieval TopK=10 → Answer → Judge; prompts mirror the legacy harness). First run: 44.4% (temporal 3.8%); root cause: Core context lacked session-date anchors so temporal questions could not resolve relative time. Fix: prefix each context with its `[session date]` and append `(Conversation timeline: ...)` to the question (same as legacy) → re-run **QA accuracy 66.7%** (single_hop 0.659, temporal 0.846, multi_hop 0.273). Still below the legacy conv-30 baseline (~85%, which includes rerank/multi-query). `-qa` mode needs the Gateway LLM.
**LoCoMo-on-Core multi-query results retracted (2026-12-17):** `mergeRetrievalItems` had a bug — the primary query's quota was exactly topK and filled `out`, so `len(out)>=topK` broke the loop before variants were ever added. Earlier numbers (multi-query 66.7→69.1, rerank+mq 75.3, K20+rerank+mq 81.5) were produced with that buggy code and are NOT valid evidence for multi-query (likely LLM judge noise). Fixed: primary keeps topK−variantQuota, variants get their own quota (`TestMergeRetrievalItemsAllowsVariantsAfterFullPrimary`). After fix, full evidence recall: baseline 0.5134 → multi-query 0.5045 (no gain). The rerank 72.8% result does not depend on the multi-query merge and stands (to be re-confirmed separately).
**LoCoMo-on-Core QA rerank (2026-12-16, conv-30):** Added `locomocore.VectorCosineReranker` (implements Core `ports.MemoryReranker`, re-embeds query/candidates for cosine ordering) and `-qa-rerank`. conv-30 QA: baseline 66.7 → rerank **72.8%** (multi_hop 0.273→0.455). Note: the rerank path is unaffected by the multi-query bug; the multi-query numbers (75.3%, 81.5%) are retracted pending re-measurement.
**LoCoMo-on-Core QA re-measure after the bug fix (2026-12-17, conv-30):** After the multi-query merge fix, re-ran "TopK=20 + rerank (no multi-query)": **QA accuracy 82.7% (67/81; multi_hop 0.727, single_hop 0.818, temporal 0.885)**, up from TopK=10+rerank 72.8% and close to the legacy ~85%. This does not rely on the retracted multi-query path.
**LoCoMo-on-Core QA full re-measure (2026-12-17, TopK=20 + rerank)** — conv-26: 68.4% · conv-41: 74.3% · conv-42: 67.3% (134/199), legacy 61.3% · conv-43: 64.6% (115/178), legacy 62.4% · conv-47: 72.7% (109/150), legacy 70.7% · conv-48: 63.9% (122/191), legacy 61.3% · conv-49: 65.4% (102/156), legacy 60.9% (113/152; multi_hop 0.581, open_domain 0.375, single_hop 0.837, temporal 0.741), legacy 71.1% (104/152; multi_hop 0.375, open_domain 0.615, single_hop 0.743, temporal 0.865), legacy harness conv-26 full 65.1%.

**LoCoMo-on-Core QA re-measure (2026-12-17, conv-44, 123 questions):** Same config TopK=20 + rerank: **68.3% (84/123; single_hop 0.839, multi_hop 0.600, temporal 0.583, open_domain 0)**; legacy harness same conversation full = 67.5% — roughly equal. For context the legacy full 10-conversation average is 65.97% (conv-30 85.2% is a high sample), so both conv-30 82.7% and conv-44 68.3% are at the legacy per-conversation level. A full 10-conversation Core QA run has not been done (~15 min per 123 questions).
**LoCoMo-on-Core QA full 10-conversation run complete (2026-12-17, TopK=20 + rerank, 1540 questions):** **68.7% (1058/1540)**; legacy harness full 66.0% (1016/1540) → new Core is +2.7pp higher (9/10 conversations equal or better; only conv-30 85.2→82.7 is -2.5). Categories: single_hop 0.7705 (648/841), temporal 0.6885 (221/321), multi_hop 0.5319 (150/282), open_domain 0.4062 (39/96). Summary `~/.hippora/evaluation/locomo-core-all-conv-qa-k20-rerank-fixed-summary.json`.
**RET-003 RRF fusion evaluation (2026-12-17, 25 human-labeled v2 queries, TopK=10, real Ollama nomic-embed-text + 4334 Core vectors):** Added `cmd/eval-rrf-fusion` (same db/query/cutoffs: fts5_only / vector_only / rrf_fused). FTS5-only MRR 0.4533, Recall@10 0.5367, NDCG@10 0.4482; Vector-only MRR 0.5488, Recall@10 0.8267, NDCG@10 0.6141; **RRF fused MRR 0.6026, Recall@1 0.52 (vs vector 0.40), Recall@10 0.8267, NDCG@10 0.6502**. Fusion beats single routes on MRR/NDCG/@1; Recall@10 ties vector. Report `~/.hippora/evaluation/rrf-fusion-report.human-reviewed-v2.json`.

**RET-006 retrieval trace (2026-12-17):** Added `internal/core/application/retrieval_trace.go` `RetrievalTrace` + `RetrievalService.SearchTraced(ctx, input) (RetrievalResult, RetrievalTrace, error)`. Records QueryHash (sha256 prefix, no raw query), Scopes, RouteNames, per-route returned/accepted counts, Filtered/FilterReasons (scope/lifecycle), FusedCount/FusedIDs, GraphExpansion, Reranked/RerankInputIDs/RerankOutputIDs/RerankChanged, SelectedIDs, TokenBudget/EstimatedTokens/Truncated, LatencyMS. **No query text or Memory content is recorded.** Search behaviour is unchanged (delegates to the same internal search); 5 new tests cover route counts, scope filter reasons, rerank trace, no content leak, Search/SearchTraced parity.

**RET-007 Context Assembly quality evaluation (2026-12-17, 25 human-labeled v2 queries, Core RetrievalService + Ollama Vector Route, TopK=10):** Added `internal/retrieval/evaluation/context_quality.go` `EvaluateContextQuality` (token budget honored, duplicate memory IDs/content, provenance coverage, truncation correctness, context-bundle recall/MRR/hit rate) and `cmd/eval-context-quality`. Results: **no budget** avg tokens 695.08 (max 1040), budget violations 0, duplicates 0, provenance coverage 1.0, truncation correct 25/25, **context recall 0.8267 / MRR 0.6026 / hit 0.88**; **budget=300** avg 280.84 (max 300), budget honored, truncation reported 25 and correct 25, **recall 0.6533 / MRR 0.5767**. Reports `~/.hippora/evaluation/context-quality-report.human-reviewed-v2{,-budget300}.json`.

**RET-008 valid time (2026-12-17):** Core `domain.Memory` gets `ValidFrom`/`ValidUntil` (migration 5: ALTER TABLE memories ADD COLUMN valid_from/valid_until TEXT; `CreateMemoryInput` accepts them; sqlitecore create/update/select/scan round-trip). `RetrievalInput.AsOf *time.Time` filters out Memories whose validity window does not cover the instant (nil bounds = open-ended); trace records `FilterReasons["validity"]`. Unit tests cover window boundaries and the trace filter reason. Ran migration on the real `~/.hippora/core.db` (backup `core.db.bak-schema4-20261217162945.db`) → schema 5, 4334 memories intact. Note: multi-hop graph expansion (depth ≤ 2) already has implementation + tests; dedicated temporal/multi-hop evaluation still pending.

**RET-008 dedicated temporal/multi-hop evaluation (2026-12-17):** Added `internal/core/application/retrieval_temporal_multihop_eval_test.go` fixture: temporal scenario (SQLite fact valid Jan–Apr / PostgreSQL fact valid from Apr) checks AsOf=Feb returns only the first, AsOf=May only the second, no-AsOf returns both; multi-hop scenario anchor→middle→leaf checks MaxGraphDepth=1 reaches middle not leaf, MaxGraphDepth=2 reaches leaf. All pass.

## 3. P1 — Retrieval and Vector

| ID | Task | Status | Dependencies | Acceptance criteria |
|---|---|---|---|---|
| RET-001 | Exact/FTS5 correctness and benchmark set | Foundation exists; extend | PIPE-005 | Reproducible dataset, Scope/lifecycle negative cases, Recall baseline |
| RET-002 | Live Vector Retrieval evaluation | First human-labeled 25-query run complete (small sample; expand) | PIPE-006 | Real Ollama embeddings and annotated query set |
| RET-003 | RRF fusion quality | Evaluated on the 25-query human v2 set: RRF MRR 0.6026 > vector 0.5488 > fts5 0.4533 | RET-001/002 | Compare single/multi-route Recall, MRR, NDCG |
| RET-004 | Concrete Reranker Provider | Added `vectorreranker.CosineReranker` (Core Provider; error/timeout/integrity tests); RRF fusion evaluation still RET-003 | RET-003 | At least one provider; error, timeout, candidate integrity tests |
| RET-005 | HNSW ANN admission evaluation | First live run failed (Recall@10 0.72<0.95); not default | RET-002 | Exact baseline; meet Recall@K, MRR, NDCG, P95, memory, build-time thresholds |
| RET-006 | Retrieval Trace/Debug | Added content-free `RetrievalService.SearchTraced`: route/candidate counts, filter reasons, fusion, graph expansion, rerank, selected IDs, tokens, latency; no query/content | RET-003 | Trace routes, candidates, fusion, reranking, filters without logging content |
| RET-007 | Context Assembly quality | Added `EvaluateContextQuality` + `cmd/eval-context-quality`; v2 run: no-budget recall 0.8267; budget 300 honored, truncation 25/25, recall 0.6533 | RET-003/006 | Test token budget, deduplication, provenance, truncation, task relevance |
| RET-008 | Temporal/Multi-hop Retrieval | Core valid_from/valid_until + AsOf filter (migration 5); dedicated temporal/multi-hop eval fixture (AsOf window + 2-hop graph) passes | RET-007 | Dedicated evaluation for historical facts, valid time, multi-hop evidence |
| RET-009 | Large-scale performance benchmark | Synthetic 10k/50k/100k run done (perf only); semantic quality/admission still RET-005 | RET-005 | 10k/50k/100k reports with hardware, model, data, and config |

Metrics include Recall@K, Precision@K, MRR, NDCG, P50/P95, index build time, memory, and context-token efficiency. A dedicated vector DB is not a first-release requirement; evaluate SQLite Vector and ANN first.

**MEM-001 Extraction Quality evaluation harness (2026-12-17):** Added `internal/extractionquality` (`LoadDataset` JSONL: `id`, `event`, `gold[{type,content}]`; `Evaluate` compares predictions: normalized-content equality/containment; outputs precision, recall, F1, hallucinated, omitted, hallucination_rate, omission_rate, type_accuracy/wrong_type) + `cmd/eval-extraction-quality -dataset -predictions [-out]`. Unit tests included (perfect / hallucination+omission+wrong type / load validation). **No human-labeled extraction set yet**, so no live extraction-quality evaluation; MEM-001 is not claimed complete.

**INF-003 Integrity Audit (2026-12-17):** Added `internal/adapters/sqlitecore/integrity.go` `AuditIntegrity(ctx, store)` + `cmd/core-integrity-audit -db <path> [-out]` (read-only `OpenReadOnly`). Checks: SQLite `integrity_check`, `foreign_key_check`, orphan relations (source/target missing memory), orphan operation targets, orphan FTS rows, live memory missing FTS, deleted memory still in FTS, orphan vectors, vector revision drift (`memory_updated_at<>updated_at`, only when memory_vectors exists), memory without a `memory_created` operation. **Real `~/.hippora/core.db` result: `ok: true`, no findings** (counts: memories 4334 / memory_fts 4334 / memory_vectors 4334 / memory_operations 4334 / relations 0). Unit tests cover clean store and FTS-drift detection. Report `~/.hippora/evaluation/core-integrity-audit.json`.

**MEM-009 deletion propagation (2026-12-17):** Found and fixed: after `MemoryService.Delete`, `memory_relations` pointing at the Memory remained (dangling relation still visible via `ListRelationsTo`). Fix: `transition(→deleted)` deletes the relations in the same transaction via `ports.MemoryMergeRelationRepository.DeleteRelationsForMemories` (same type-assertion path as consolidation); added `TestDeleteMemoryPropagatesToRelations`. FTS triggers and Vector `DeleteMemory` already existed. Note: restoring a deleted Memory does not restore its deleted relations (current semantics).

**INF-004 FTS rebuild/repair (2026-12-17):** Added the missing FTS derived-index rebuild: `sqlitecore.RebuildFTS(ctx, store) FTSRebuildResult` (inside a transaction wipes `memory_fts` and re-inserts from `memories WHERE status<>'deleted'` content/tags_json/entities_json) and `cmd/core-fts-repair -db <path> [-out]`. Unit test: delete one FTS row → `AuditIntegrity` reports `missing_fts_for_live_memory` → after `RebuildFTS` count=2 (deleted not re-added), no FTS findings, second rebuild idempotent. Dry run on a copy of the real DB: Before 4334 / After 4334 / Removed 0 / Added 0, `SQLite` match 10. Vector `vectorroute.Rebuild` already exists (ListMemoriesForVectorIndex only active/archived → deleted not resurrected).

**INF-001 Core Backup/Restore (2026-12-17):** Added `internal/adapters/sqlitecore/backup.go`: `BackupTo(ctx, store, dest)` (SQLite `VACUUM INTO` consistent snapshot, refuses to overwrite existing dest), `VerifyBackup` (`PRAGMA integrity_check` + `core_schema_migrations` version + memories/fts/vector/operations counts), `RestoreBackup` (verify → write dest → remove -wal/-shm → verify again); `cmd/core-backup <backup|verify|restore>`. **Real backup** `~/.hippora/evaluation/core-backup-20261217.db` (55.3MB, schema 5, memories 4334 / fts 4334 / vectors 4334 / ops 4334, integrity ok), restore drill to a temp path (4334/5/ok), `core-integrity-audit` on the backup is ok. Unit tests: round-trip, refuse overwrite, non-Core rejection.

**INF-010 Export/Data Portability (2026-12-17):** Added `internal/adapters/sqlitecore/export.go` (`ExportMemories(ctx, store, afterID, limit, includeDeleted)` stable-ID paging; `ExportRelations`) + `cmd/core-export -db -out [-include-deleted]`: `memories.jsonl` (id/type/content/scope/importance/confidence/status/tags/entities/metadata/source_ref/source_refs/valid_from/valid_until/created_at/updated_at/deleted_at) + `relations.jsonl` + `manifest.json` (schema_version 5, exported_at, counts). **Real export** `~/.hippora/evaluation/core-export-20261217/`: memories 4334 lines, relations 0. Deleted excluded by default; `-include-deleted` includes them.

**INF-007 Core HTTP Observability (2026-12-17):** Added `internal/httpapi/core_observability.go`: `withCoreObservability` middleware logs each Core HTTP request (`method`/`route`/`status`/`duration_ms`, fixed route labels: health/recall/memories/memory_by_id/not_found) and records metrics (total, by_route, status_2xx/4xx/5xx, latency_sum_ns); `CoreServer.MetricsSnapshot()` exposes a thread-safe snapshot. **Redaction**: only route labels are recorded, never query strings, bodies or raw paths (Memory IDs/credentials). Test verifies totals, route labels and no sensitive strings in logs. Retrieval has `SearchTraced` (RET-006).

**INF-008 Embedding Model Migration (2026-12-17):** Added `sqlitevector.Index.ListModels`/`DeleteModel` (model namespace isolation: delete only affects the given embedding_model) and `cmd/core-vector-migrate -action list|delete -model <id>`. Unit test verifies two namespaces coexisting, old deleted while new remains, empty model rejected. `list` on a real DB copy shows a single namespace `ollama:nomic-embed-text:latest@cda52e5…`. Rebuild uses existing `vectorroute.Rebuild` (builds a new namespace in the same DB for the current embedder ID).

**MEM-008 Decay/Expiration (2026-12-17):** `RetrievalInput.RecencyHalfLifeDays` (float64, 0=disabled default) multiplies Score by `2^(-ageDays/halfLife)` after RRF/graph expansion; `AsOf` supplies the reference time (else now). **Decay only re-ranks, never expires**: test shows an older high-importance fact first without decay, demoted but still present with strong decay, and restored to first when AsOf points to its time. Distinct from MEM-006 `ValidFrom/ValidUntil` + RET-008 AsOf filtering (validity).

**MEM-011 Memory Quality Scoring (2026-12-17):** Added `internal/memoryquality` (deterministic explainable scoring: source_attribution/content_specificity/temporal_clarity/provenance_density/confidence_calibration each 0..1, weights .25/.25/.15/.20/.15; short `signals` explain each dimension) + `cmd/core-memory-quality -db <path> [-top N] [-out]` (read-only Core, ExportMemories paging). **Real 4334**: mean 0.796 / min 0.597 / max 0.820 / low_quality(<0.4) 0; lowest signals `single_source_ref`/`thin_or_unstructured_content`/`weak_temporal_clarity`. Report `~/.hippora/evaluation/memory-quality-report-20261217.json`.

**MEM-007 Confidence Update (2026-12-17):** Added `internal/memoryconfidence`: deterministic evidence-based update. Each evidence must have a unique ID (duplicates ignored, not counted); supporting evidence raises confidence via `c += (1-c)*0.15*strength`, contradicting lowers via `c -= c*0.25*strength`, clamped to [0,1]. `UpdateResult` exposes confidence/delta/supporting/contradicting/ignored_duplicates. Tests: duplicate ID no-op, distinct evidence monotonically increases without fast saturation, contradiction decreases with bounds, validation.

**RUN-001/002 runtime cutover coverage audit (2026-12-17):** Added `internal/cutover/parity.go` + `cmd/core-runtime-audit`. Result: of 6 HTTP v1 routes, 5 have Core equivalents (health / memories CRUD / search→recall / context/build→recall.Context); **the only gap is `POST /api/v1/events`** (legacy LLM formation pipeline; Core API has no IngestEvent). Of 6 legacy MCP tools, 5 have Core equivalents; `hippora_ingest_event` is the same gap. Tests bind the inventory to the actual registered routes to prevent drift. **Conclusion**: no destructive cutover (RUN-001/002 remain incomplete), legacy entry points kept; prerequisite for RUN-003 is a Core ingest seam plus client compatibility acceptance. Report: `go run ./cmd/core-runtime-audit`.

**RUN-001/002 Core Ingest seam (2026-12-17):** Removed the only blocker. `application.API` gains `IngestEvent` (transport-neutral normalized event; raw session payloads forbidden); `Orchestrator.IngestEvent` reuses Domain Policy routing + LLM extractor + `RoutedMemoryEventProcessor.ProcessCount` (returns created count; old Process signature preserved); HTTP-only `coreruntime` returns unavailable explicitly. HTTP `POST /api/v2/events/ingest` and MCP `hippora_core_ingest_event` both enforce scope write authorization; `internal/cutover` audit updated to "all legacy capabilities have Core equivalents, gaps=0". E2E test (fake LLM + policy route + workspace metadata) proves an event is extracted into a Core Memory with SourceRef. **No destructive cutover**: legacy v1 payload shape differs; client migration/compatibility acceptance is the remaining RUN-001/002 prerequisite.

**EXT-001/002 Extension Contract + Static Registry (2026-12-17):** Added `internal/extensions`. Contract declares ID/Version/Capabilities (stable constants: core.memory.read/write, core.recall, core.trace, extension.evidence/versioning/notes)/Requires/Lifecycle (Initialize/Start/Stop); Validate rejects empty ID/version, duplicate capability/dependency, missing Lifecycle. Registry: explicit static registration, rejects duplicate IDs, missing deps, dep cycles; Start in dependency order, Stop reverse; Disable checks enabled dependents (disabled extension never blocks Core startup); no dynamic Go plugin. Tests cover validation, ordering, disable, cycle, contract copy.

**EXT-003 Extension Migration Isolation (2026-12-17):** Added `internal/extensions/migration.go`: `MigrationSet.Validate` (positive versions, no duplicates, non-empty statements), `RunMigrations` (per-extension ledger table `extension_migrations_<id>`, called only for enabled extensions, transactional, idempotent replay), `ExtensionVersion` (missing ledger returns 0). Tests: two extensions isolated ledgers, run twice n=2->0, disabled extension not migrated and Core table unaffected, validation.

**EXT-004 Evidence Extension (2026-12-17):** Added `internal/extensions/evidence`: `Record` (id/memory_id/source_ref/role supports|contradicts|context/credibility 0..1/excerpt<=200 chars), thread-safe `Store` CRUD + per-Memory grouping; `Contract` declares extension.evidence + core.memory.read. **Capability boundary**: `Validate` rejects long excerpts (>200 chars) to prevent copying Raw Session content. Tests: CRUD/per-Memory isolation, long excerpt and invalid role/credibility rejection, contract capability.

**EXT-005 Versioning Extension (2026-12-17):** Added `internal/extensions/versioning`: `Snapshot` (id/memory_id/version/type/content/importance/confidence/tags/entities/metadata/source_ref/recorded_at/change_note) + append-only `Store` (per-Memory, strictly increasing versions, duplicate snapshot id rejected; History/Latest return deep copies); `RecordFromCore` captures a snapshot of Core Memory's current state, `Contract` declares extension.versioning + core.memory.read. **Decoupling verified**: after the Core Memory is mutated, recorded Snapshots are unchanged. Tests: append-only order, duplicate/non-increasing version rejection, deep-copy decoupling, contract capability.

**EXT-006 Notes/Wiki Extension (2026-12-17):** Added `internal/extensions/notes`: `Note` (id/title/markdown/links note IDs/memory_refs Core Memory IDs/tags/created_at/updated_at) + `Store` (CRUD, List, Backlinks, NotesReferencing, deep copies) + `Contract` (extension.notes + core.memory.read). Independent in-memory Store does not modify Core tables; Note has no raw session field. Tests: links/backlinks/Memory refs/deep copy/validation/contract.

**EXT-007 Unified Knowledge Retrieval (2026-12-17):** Added `internal/extensions/unified`: `KnowledgeItem` (kind memory|note, id, title, text, score, source, routes, memory/note pointer); `Retriever.Recall` recalls Memories via Core RetrievalService then merges Note passages referencing them (score inherited x0.95, note_link route), sorted by score with kind/id deterministic tie-break. Tests: real Core + Notes store mixed return, provenance fields, raw evidence ahead of commentary, validation.

**EXT-008 Dreaming Extension (2026-12-17):** Added `internal/extensions/dreaming`: `Proposal` (id/scope_id/kind merge|relate|refine|prune/targetIDs/rationale<=500, no raw session) + `Store`: Propose (timestamps set by store), Transition (propose->pause/resume/approve/apply/reject/rollback, illegal transitions rejected), Get/List/Events (audit log). **Suggestions only, no execution**: apply only marks status; real execution belongs to separate Consolidation. Tests: full lifecycle, illegal transitions/duplicates/terminal states, rationale and kind validation.

**CON-008 Consolidation Lineage (2026-12-17):** Added `internal/consolidation/lineage`: `Record` (derived_memory / source_memories stable IDs / plan_id / fingerprint / operation_type / applied_at) + append-only `Store` (ByDerived deep copies, duplicate/invalid record rejection); `Build` derives a record from plan fingerprint + decision targets. **Wired into execution**: optional `consolidation.application.Options.Lineage` Recorder; `ExecutePlan` records lineage after successful Core execution (applied); errors surfaced explicitly. Integration test: real Service execution -> ByDerived returns a record with matching sources and fingerprint.

**CON-005 Decision History (2026-12-17):** Added `internal/consolidation/decisions`: `Record` (id/scope/statement/rationale/alternatives/outcome pending|succeeded|failed|superseded/source_refs/memory_refs/decided_at/updated_at) + append-only `Store` (Add/Get/ByScope time-sorted/Supersede); statement/rationale length limits prevent raw Session content. Tests: scope ordering, Supersede, duplicate/long/invalid outcome/duplicate alternative rejection.

**CON-006 Knowledge Abstraction (2026-12-17):** Added `internal/consolidation/abstraction`: `Derive(id,statement,scope,evidence,minEvidence)` derives an `Abstraction` (statement/sorted evidence chain IDs/confidence 0.5+0.1*n capped 0.95/created_at) from independent `Evidence` (id/memory_id/source_ref/claim/scope_id). Guards reject: fewer than minEvidence (default 2), duplicate evidence id or Memory ID (repetition != independence), out-of-scope, empty/long statement, over-generalization (always/never/all need >=3 evidence); `Verify` checks the evidence chain remains complete. Tests cover all guards and chain.

**CON-009 Update Proposal Workflow (2026-12-17):** Added `internal/consolidation/proposal`: `Classify` (merge/conflict=high, update/relate=medium, create/noop=low, unknown fail-closed=high); `Proposal` (plan_id/fingerprint/risk/rationale/approve/reject) + Store (one proposal per plan fingerprint, idempotent create, one-time approve/reject); `Gate` (implements `ports.ExecutionPolicy`: low risk uses base policy, medium/high require an approved proposal with matching fingerprint; applied replay allowed). Tests: classification, missing/unapproved/mismatched-fingerprint blocking, approval, low-risk & replay bypass, proposal lifecycle.

**CON-003 Experience Extraction (2026-12-17):** Added `internal/consolidation/experience`: `Extract` derives an Experience (statement/session_ids/memory_refs/source_refs/confidence 0.5+0.1*n capped 0.95/extracted_at) from Observations (id/session_id/memory_id/source_ref/content<=500). Guards: at least 2 sessions, duplicate observation id, repeated Memory (not independent), long raw-like content, empty id/statement all rejected; evidence chain sorted+deduped with all sources preserved. Tests cover cross-session, evidence preservation and guards.

## 4. P1/P2 — Memory Intelligence and Lifecycle

| ID | Task | Status | Dependencies | Acceptance criteria |
|---|---|---|---|---|
| MEM-001 | Extraction Quality Evaluation | Added `internal/extractionquality` harness + `cmd/eval-extraction-quality` (precision/recall/F1/hallucination/omission/type accuracy); **no human-labeled dataset yet**, no live evaluation | PIPE-003 | Labeled set for precision, recall, hallucination, omissions |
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
