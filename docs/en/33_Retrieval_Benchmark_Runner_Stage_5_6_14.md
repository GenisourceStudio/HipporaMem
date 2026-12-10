# Stage 5.6.14 — Retrieval Benchmark Runner

## Goal

Connect the offline metrics from Stage 5.6.13 to the real HipporaMem Core RetrievalService. For each benchmark query, the Runner calls `RetrievalService.Search`, preserves the actual ranking and route provenance, and computes Precision / Recall / HitRate / nDCG / MRR.

## Execution Flow

```text
Manifest + JSONL Dataset
        |
        v
Retrieval Evaluation Runner
        |
        v
Core RetrievalService.Search
        |
        +-- FTS5 Route
        +-- Optional Recall Routes
        +-- RRF Fusion
        +-- Graph Expansion
        |
        v
Ranked Memory IDs + Route Trace
        |
        v
Metrics + JSON Report
```

The Runner depends on a Searcher interface implemented directly by the existing `*application.RetrievalService`; no wrapper is required. Queries execute independently. A failure reports the affected Case ID and aborts the run rather than emitting an apparently complete partial report.

## Manifest

Example:

```json
{
  "version": "retrieval-runner-v1",
  "dataset_kind": "synthetic",
  "cutoffs": [1, 5, 10],
  "retrieval": {
    "visible_scopes": [
      {"type": "project", "id": "hipporamem"}
    ],
    "top_k": 10,
    "candidate_limit": 50,
    "rrf_constant": 60,
    "max_graph_depth": 1,
    "max_neighbors_per_node": 5,
    "token_budget": 0,
    "include_archived": false,
    "disable_graph_expansion": false
  }
}
```

The manifest rejects unknown fields, missing versions, invalid dataset kinds, duplicate or out-of-range cutoffs, and invalid scopes. The Runner normalizes RetrievalService defaults and records the effective configuration to make experiments reproducible.

## Dataset and Predictions

The dataset uses the Stage 5.6.13 JSONL format. Each case provides a query and ground-truth Memory IDs. Generated predictions preserve the exact order returned by the service; the Runner does not reorder or deduplicate results.

## Experiment Observability

The run result includes:

- Dataset Kind / Version / Fingerprint.
- Runner Version.
- Full retrieval configuration and visible scopes.
- Ranked Memory IDs for each query.
- Per-query hit counts for each recall route.
- Number of returned graph-expanded items.
- Precision@K / Recall@K / HitRate@K / nDCG@K / MRR.

Route hit counts represent the number of returned items tagged with each route. One item may be tagged by multiple routes, so route counts must not be summed as a unique-result total.

## Read-only Guarantee

The CLI uses `sqlitecore.OpenReadOnly`:

- Opens SQLite with `mode=ro`.
- Does not run schema migrations.
- Does not change journal mode or WAL settings.
- Does not change database file permissions.
- SQLite rejects writes through the connection.
- The Runner only calls RetrievalService.Search; it does not call Memory Create / Update / Archive / Delete.
- Report output uses exclusive file creation and refuses to overwrite an existing report.

A read-only SQLite connection to a WAL database still needs access to its WAL state. If the SQLite environment cannot open the database read-only, the CLI must fail rather than fall back to read-write mode.

## CLI

```bash
go run ./cmd/eval-retrieval \
  -manifest ./benchmarks/retrieval-v1.json \
  -dataset ./benchmarks/retrieval-v1.jsonl \
  -db ./data/hippora.db \
  -out ./artifacts/retrieval-run.json
```

When `-out` is omitted, JSON is written to stdout. The database must already be an initialized HipporaMem Core database; this command cannot initialize a new database.

## Current Boundaries

The Runner is connected to the real Core RetrievalService and SQLite FTS5. Optional Vector / Semantic routes can be injected through `NewRetrievalServiceWithRoutes`; this CLI currently uses the default FTS5 route. This stage does not claim validation with a real vector model, external embedding provider, or production graph route.

Tests cover fake Searcher parameter forwarding and failure handling, plus end-to-end retrieval through a SQLite-backed Core RetrievalService.
