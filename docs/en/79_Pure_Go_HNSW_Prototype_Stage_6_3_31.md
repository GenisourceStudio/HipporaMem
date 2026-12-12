# Stage 6.3.31 — Pure-Go HNSW ANN Prototype

## M2 Pro Exact-Search Baseline

Five-run medians from Stage 6.3.30 on Apple M2 Pro (darwin/arm64):

| Vectors | Exact-query median | Median B/op | Median allocs/op |
|---:|---:|---:|---:|
| 1,000 | 7.08 ms | 3,385,539 | 17,995 |
| 5,000 | 36.81 ms | 17,194,618 | 86,020 |
| 10,000 | 72.89 ms | 34,849,560 | 171,039 |

From 5k to 10k, both query time and allocations nearly double, supporting linear growth in the current full vector read, decode, and exact ranking path. The 1k samples vary more. Go benchmark averages are not online p95 latency.

## Prototype Decision

Uses pure-Go coder/hnsw, pinned to `v0.0.0-20260622133054-36cab6028fed` (upstream commit `36cab6028fed`, 2026-06-22), which includes the Search-Layer result bound and early-termination correction. Upstream license: CC0-1.0.

HNSW is not enabled by default and Bootstrap is unchanged. FTS5 and the exact SQLite Vector Route remain intact.

## Architecture and Consistency

- SQLite Vector Index remains the durable store for vector snapshots. A model-specific snapshot interface exposes current revision, Scope, and lifecycle metadata.
- HNSW graphs live in memory and are reconstructed at startup from SQLite payloads without calling Embedding again.
- Adds an optional Float32Vector view. Ollama float64 coordinates are cast to float32; LexVec sparse vectors are densified over 4,096 dimensions; persisted payload format is unchanged.
- The optional ApproximateVectorIndex path queries partitions for the requested Scope and Active / Archived state instead of taking a global ANN Top-K and filtering afterward.
- Vector Route reloads each ANN candidate from canonical Memory and rechecks revision, Scope, and lifecycle.
- Graphs are partitioned by Model ID + Scope + Active / Archived. A read/write lock protects graph mutation and search.
- PutIfCurrent commits the conditional SQLite write before updating the graph; an old revision cannot replace a newer node. DeleteMemory removes both persisted vectors and the current graph node.
- HNSW is a disposable derived cache. Model IDs never mix. Graph-file persistence and mmap are not implemented; restart reconstruction reads SQLite.

## Validation

Tests cover Scope isolation, Active-only, IncludeArchived, exclusion after deletion, stale revision replay, rebuilding from persisted payloads without re-embedding, and Recall@10 against exact cosine ground truth on 900 synthetic vectors.

Run the Exact / HNSW comparison benchmark:

    go test ./internal/adapters/vectorroute -run '^$' -bench 'Benchmark(SQLiteVectorRouteExactSearch|HNSWVectorRouteSearch)$' -benchmem -count=5

Database setup and graph construction occur before timing starts. This measures steady-state query cost and excludes startup reconstruction.

## Limitations and Follow-up

- Scope/lifecycle partitions increase graph count as Scope cardinality grows.
- LexVec's dense float32 view uses more memory than its sparse payload.
- HNSW is fully resident in memory; RSS, build time, delete reconnection, and restart reconstruction at production scale remain to be measured.
- No real Ollama + M2 Pro HNSW benchmark has run. No 100k p95 acceptance claim is made, and the default retrieval path has not changed.
- Next, use real Ollama to measure Recall@1/5/10, MRR, NDCG, RSS, and cold-start rebuild time, and compare Exact / HNSW on target Mac hardware.

Upstream:
- https://github.com/coder/hnsw
- https://github.com/coder/hnsw/commit/36cab6028fed4adc9c3edf2323a06f0a95c1f030
- https://qdrant.tech/documentation/manage-data/indexing/
