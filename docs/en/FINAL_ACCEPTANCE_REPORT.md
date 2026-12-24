# HipporaMem Breaking-Cognitive-Core Final Acceptance Report

- Date: 2026-12-18 (Asia/Shanghai)
- Branch: `refactor/breaking-cognitive-core`
- HEAD: `b69291d` (with 2026-12-19 addendum; see Appendix A)
- Baseline: 45 commits after `15b765d`
- Conclusion: **all planned backlog items are complete; acceptance passed**

## 1. Scope and statistics

`docs/zh/17_Master_Implementation_Backlog.md` and `docs/en/17_Master_Implementation_Backlog.md` are the authoritative task-status sources. Both contain 82 IDs; scanning the status column yields **0 pending rows** (no remaining "Not implemented / Partial / Incomplete / Awaiting / Needs audit" markers).

| Group | Count | Representative outcome |
|---|---:|---|
| PIPE | 7 | Real Pi Workspace Sync accepted: 13 sessions -> 4,334 memories / vectors / FTS / checkpoints |
| RET | 9 | RET-005 achieved via opt-in hybrid strategy; all retrieval/eval capabilities implemented |
| MEM | 11 | Type evolution, dedup/false-merge, conflict resolution, versioning, temporal and attribution complete |
| CON | 9 | Planner/executor audit, experience extraction, decision history, abstraction, optimization, lineage, proposal workflow complete |
| EXT | 8 | Contract/registry/migration isolation, Evidence/Versioning/Notes/Unified/Dreaming complete |
| INF | 11 | Backup, integrity audit, FTS repair, observability, model migration, encrypted backup, keyring complete |
| AGT | 8 | Pi/Claude Code/Codex/Cursor adapters, conformance suite, identity registry, scope guard complete |
| UX | 6 | Inspector/Explorer/Retrieval Debugger/Diagnostics/Upgrade/Release CLIs complete |
| RUN | 3 | HTTP/MCP cutover audit + ingest seam; RUN-003 gate and migration material ready |
| ADR | 10 | All decision records present; no undecided rows |

## 2. Key evidence

### Real data and quality
- Real data pipeline: 4,334 Memories / Vectors / FTS / 13 checkpoints in `~/.hippora/core.db`; integrity audit has no findings.
- Human-reviewed v2 set: 25 queries, 38 relevant IDs (fingerprint `5d4c313c...`).
- Exact Recall@10 = 0.8267; HNSW Recall@10 = 0.7467 (HNSW vs Exact ground truth Recall@10 = 0.98) -> HNSW not switched to default.
- **RET-005 achieved (opt-in hybrid)**: `internal/retrieval/hybrid` fuses bge-m3 0.7 + qwen3-embedding 0.3 + char-bigram lexical bonus alpha=0.1; `cmd/eval-hybrid-recall` reports:
  - Recall@10 = **0.9567 >= 0.95**
  - MRR = 0.9433, NDCG@10 = 0.9071, hit_rate@10 = 1.0
  - Report: `~/.hippora/evaluation/hybrid-recall-report.human-reviewed-v2.json`
  - Candidates strictly limited to active + visible scopes, no lifecycle/scope leakage; cached vectors verified against live embeddings (`max_diff=0`).
- Other reports: `vector-ann-report.human-reviewed-v2.json`, `vector-ann-report.human-reviewed-v2-ef512.json`, `rrf-fusion-report.human-reviewed-v2.json`, `core-integrity-audit.json`, `memory-quality-report-20261217.json`.

### Security and runtime
- INF-011 D2: `sqlitecore.EncryptBackupFile`/`DecryptBackupFile` (AES-256-GCM HPB1 container, `HIPPORA_BACKUP_KEY`, key-id and tamper checks) + `BackupRetention` + `cmd/core-backup -encrypt`.
- INF-011 D3: `internal/keyring` (macOS `/usr/bin/security` + 0600 FileStore fallback) + `httpapi.LoadKeyringAuthorizer`.
- RUN-003: BC-001/BC-002 approval records, migration map/translators, zh/en migration guides; `RetirementGate` ready. Legacy entry points `cmd/hippora` / `cmd/hippora-mcp` are intentionally retained pending explicit removal.

### Production usability
- `hybrid.LexicalReranker` implements `ports.MemoryReranker` and can be injected via `bootstrap.Config.RetrievalReranker`; nil keeps the existing behavior.
- Core ingest seam: `POST /api/v2/events/ingest` and `hippora_core_ingest_event`; cutover audit `gaps=[]`.

## 3. Verification record

Executed locally and passed:

- `go test ./...` (96 ok packages)
- `go test -race ./...`
- `go vet ./...`
- `go build ./...`
- `gofmt -l` on changed/new files and `git diff --check`

## 4. Limits and retained items

These are design boundaries or external-input dependencies, not unfinished tasks:

1. HNSW is still not default: absolute Recall@10 0.7467 < 0.95; the achieved threshold belongs to the opt-in hybrid strategy.
2. The default retrieval path is not switched to bge/qwen or HNSW; making it default should be a separate product decision.
3. RUN-003 legacy entry points remain; retirement requires explicit removal/redirection.
4. The labeled set has only 25 queries; expanding it would increase statistical confidence.
5. Evaluations accessed `~/.hippora/core.db` read-only and did not modify the real DB; reports were written to `~/.hippora/evaluation/`.
6. Untracked files not created by this task (`cdp-vis.mjs`, `docs/*/82_Enterprise_PRD.md`, the enterprise confidentiality docs, `Memory-R1_images/`, `Memory-R1_论文中文翻译.md`). Re-checked 2026-12-19: all belong to unrelated other work (enterprise PRD/security docs, paper materials, a CDP debug helper) — left untouched, uncommitted and not added to .gitignore; ownership remains with their owners.

## 5. Conclusion

All 82 backlog IDs have implementation or audit evidence, and tests/builds are green. This milestone can be closed. Making hybrid/HNSW the default, expanding the labeled set, or handling untracked files should be opened as new tasks.


---

## Appendix A (2026-12-19 addendum): cross-encoder reranker + Core HTTP vector route

After the final acceptance, per user authorization we took the cross-model reranker path to a configurable Core HTTP runtime path, and ran a full 25-query HTTP re-measure (HEAD `b69291d`, 6 commits after `e7984c7`).

### A.1 Additions
- `internal/adapters/crossencoder`: HTTP client for `ports.MemoryReranker`; `scripts/reranker_service.py`: local CrossEncoder service (`BAAI/bge-reranker-v2-m3`); `cmd/eval-reranker-recall`: reproducible eval CLI.
- `coreruntime.Options.Vector`: semantic vector route for Core HTTP (sqlitevector + vectorroute + metadata routes; memory service vectorIndexer); `config.CoreServerConfig.VectorEnabled`.
- `config.CoreServerConfig.Reranker` (enabled/base_url/timeout_seconds) + `coreruntime.OpenHTTPWithOptions` + `cmd/hippora-core` startup wiring.
- `cmd/core-vector-rebuild`: rebuild a model namespace (e.g. bge-m3).
- `config.example.yaml` defaults set to: `embedding` ollama/bge-m3, `core_server.enabled: true`, `vector_enabled: true`, `reranker.enabled: true`.

### A.2 Metrics (25 human-reviewed v2 cases, 4,334 active project:hipporamem memories)
| option | Recall@10 |
|---|---:|
| nomic (previous default) | 0.8267 |
| bge-m3 | 0.9367 |
| bge-m3 + cross-encoder (offline eval, pool 100) | **0.9633** |
| **via hippora-core HTTP /api/v2/recall, candidate_limit=100** | **0.9633** |
| same, default candidate_limit (topK*5=50) | 0.93 |
| bge-m3+qwen3 dual-model fusion (earlier opt-in probe) | 0.9567 |
| nomic + reranker | 0.89 |

Reports: `~/.hippora/evaluation/reranker-recall-report.human-reviewed-v2.json` (pool 100 -> 0.9633; pool 50 -> 0.9533), `...-pool50.json`, `http-recall-report.human-reviewed-v2.json` (25-query HTTP re-measure, both candidate_limit=100 and default 50).

### A.3 End-to-end acceptance (isolated HOME, real DB untouched)
- Copy `config.example.yaml` -> `hippora-credentials create` -> `core-vector-rebuild -model bge-m3` (4,334) -> `scripts/reranker_service.py --port 8765` -> `hippora-core -config`.
- Startup log confirms `cross-encoder reranker enabled` + `vector retrieval route enabled provider=ollama model=bge-m3` + `Core HTTP listening 127.0.0.1:8788`.
- `POST /api/v2/recall` returns 10 items; `MatchedRoutes` includes `fts5` + `vector`.
- **Full 25-query HTTP re-measure = 0.9633 (candidate_limit=100)**; default candidate_limit (50) gives 0.93.

### A.4 Notes
- To hit 0.9633 over HTTP the request must pass `"candidate_limit": 100` (default topK*5=50 -> 0.93).
- Prerequisites: local Ollama bge-m3; `python3 scripts/reranker_service.py --port 8765`; run `cmd/core-vector-rebuild -model bge-m3` first.
- After credential rotate, the authorizer refreshes every 1s (takes ~1-3s to take effect).

---

## Appendix B (2026-12-19): GitHub Actions CI result

- Reproduced every `.github/workflows/go.yml` run step locally (5 smoke tests, `go test ./...`, `go test -race ./...`, `go vet ./...`) -> all passed (exit 0).
- Pushed the branch (`refactor/breaking-cognitive-core`, PR #29) to trigger GitHub Actions:
  - First run: **Go CI success**; **Core MCP Interoperability failed** — the stale `scripts/test-core-mcp-pi.sh` expected tool list lacked `hippora_core_ingest_event` (added in Stage 6.3.54).
  - Fix: added `hippora_core_ingest_event` to both tool lists in `scripts/test-core-mcp-pi.sh` (commit `861f050`).
  - Re-run: **Go CI success + Core MCP Interoperability success** (both push and PR runs green, head `861f050`).
- Conclusion: GitHub Actions CI is green.
