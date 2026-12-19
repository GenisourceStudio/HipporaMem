# Stage 6.3.30 — Vector ANN Evaluation Baseline and Acceptance Gate

## Goal

Establish a reproducible exact-search performance baseline for the current Core Vector Route and define the correctness, isolation, consistency, and performance gates that a future ANN (Approximate Nearest Neighbor) backend must pass.

This stage introduces no ANN dependency, changes no Vector Port or SQLite Vector schema, and does not claim live Ollama integration or production-scale benchmarking. Exact search remains the ground truth.

## Current Exact Path

The SQLite Vector Index persists full vectors in its independently versioned vector-index schema. For a given Embedding Model ID and Visible Scope, Vector Route calls ListVectors, decodes every matching vector, computes similarity, sorts all candidates, and reloads canonical Memory rows to verify revision, Scope, and lifecycle.

Query work therefore grows linearly with the number of visible vectors and vector dimensions, and matching vector payloads are materialized in memory. Core Scope and lifecycle checks before and after RRF are security invariants; an ANN backend must not remove them.

## Reproducible Exact Performance Baseline

A Go benchmark named BenchmarkSQLiteVectorRouteExactSearch is added.

- Uses a temporary SQLite Core database and the existing SQLite Vector Index.
- Covers 1,000, 5,000, and 10,000 Memories. All samples share one Project Scope to measure growth within a single visible Scope.
- Uses a deterministic local 128-dimensional fixture Embedder. It makes no network calls, requires no Ollama service, and consumes no model tokens.
- Database creation, vector generation, and index population happen before timing starts. The timed section covers Vector Route Search only.
- Reports Go benchmark ns/op, B/op, and allocs/op, plus vectors/op.

Run from the repository root:

    go test ./internal/adapters/vectorroute -run '^$' -bench '^BenchmarkSQLiteVectorRouteExactSearch$' -benchmem -count=5

This measures storage traversal and similarity ranking, not semantic quality from a production embedding model or end-to-end Ollama latency. Go benchmark ns/op is an average across repeated operations, not an online p50 / p95 latency distribution.

## ANN Candidates and Constraints

| Candidate | Strength | Constraints to validate | Current disposition |
|---|---|---|---|
| SQLite sqlite-vec | SQLite integration and simple deployment; the modernc.org/sqlite distribution exposes a Go integration path | Its current KNN path must not be assumed to provide HNSW / IVF ANN; verify the actual algorithm, filter order, and scaling | Useful as a SQLite-integrated control, not presumed to solve linear scanning |
| SQLite Vec1 | IVFADC / OPQ approximate retrieval while staying in the SQLite process | Validate C-extension packaging / loading with the current CGO-free SQLite driver; test Scope partitioning and filtered recall explicitly | Research candidate; do not integrate yet |
| Pure-Go HNSW (for example, coder/hnsw) | Embeddable in a single-machine process without a separate vector service or CGo | Persistence, startup recovery, model namespaces, and Scope partitioning must be supplied; pin and govern dependency versions / API stability | First in-process prototype candidate |
| USearch | ANN index capabilities and serialization interfaces | Go integration uses CGo and native build / distribution; validate platform build matrix and licensing | Not the default candidate for now |
| Qdrant | Separate vector service with HNSW and Payload Filter indexes | Adds deployment, backup, upgrade, connection, and failure-recovery operations; validate filter-aware ANN Recall and Scope isolation | Retain as the dedicated-service alternative |

Important: sqlite-vec and SQLite Vec1 are different projects. The Go integration path for sqlite-vec must not be confused with Vec1's IVFADC ANN capability. Do not select a backend merely because product names or APIs appear similar.

References:
- SQLite Vec1: https://www.sqlite.org/vec1.html
- sqlite-vec: https://github.com/asg017/sqlite-vec
- modernc SQLite: https://pkg.go.dev/modernc.org/sqlite
- coder/hnsw: https://github.com/coder/hnsw
- USearch: https://github.com/unum-cloud/usearch
- Qdrant Indexing: https://qdrant.tech/documentation/concepts/indexing/
- Qdrant Filtering: https://qdrant.tech/documentation/concepts/search/#filtering

## ANN Acceptance Criteria

Before any ANN Adapter or dedicated vector service enters the default path, compare it with exact retrieval over the same dataset, Embedding Model ID, Scope, and lifecycle conditions.

### 1. Retrieval Quality

- Use exact results as ground truth and report at least Recall@1, Recall@5, Recall@10, MRR, and NDCG@K.
- Initial admission target: Recall@10 of at least 0.95 in each major filter scenario. Any shortfall must be documented with its quality loss and applicability limits.
- Cover one Scope, multiple Visible Scopes, Active-only, IncludeArchived, and multiple vector corpus sizes.
- Do not report only global unfiltered Recall; report Recall after Scope filtering separately.
- Core must reload canonical Memory rows and re-check revision, Scope, and lifecycle for ANN candidates. Any unauthorized or Deleted Memory hit is an automatic rejection.

### 2. Consistency and Recovery

- Embedding Model ID must include stable identity sufficient to distinguish model weights / manifest. Different model spaces must never mix.
- An old revision must never overwrite a newer vector after Memory update. Visibility after archive, restore, and delete must match the exact path.
- Support stable-ID-paginated rebuilds of historical vectors. If an ANN graph can be rebuilt from persisted vectors, it should not needlessly call the LLM / Embedding service again.
- Test process restart, index rebuild, partial write failure, repeated writes, concurrent updates, and deletion.
- Vector indexes are derived data; an index failure must not roll back canonical Memory.

### 3. Performance and Resources

At minimum, compare 1k, 5k, 10k, and 100k vectors per Model ID / representative Scope. Extend the corpus when the expected deployment size is larger.

Record:
- Query p50 / p95 / p99 latency and throughput;
- Index build, incremental insert / update, and delete latency;
- Cold start, persisted-index load, and failure-recovery rebuild time;
- Process RSS, index memory, and database / index disk footprint;
- Recall@K and candidate counts under each filter condition;
- Embedding generation time separately from ANN query time.

Provisional performance decision gate: at 100k vectors, ANN Query p95 should improve by at least 2x over the exact baseline while satisfying the quality and isolation gates above. If the gain does not justify memory, disk, and operational complexity, keep exact retrieval or use a hybrid strategy. Confirm the final gate using measurements on target hardware.

## Follow-up Sequence

1. Run this benchmark on the target Mac and preserve the Go version, CPU, database configuration, and complete output as the reproducible exact baseline.
2. Complete live embedding / write / retrieval integration with the real Ollama Model ID / Manifest. Measure embedding and Search latency separately; CI HTTP stubs are not a substitute for a live service check.
3. Prototype SQLite Vec1 and pure-Go HNSW against the same dataset and filters. Evaluate Qdrant only if an in-process solution cannot meet the target.
4. After quality, recovery, and resource gates pass, add an ANN Port / Adapter or dedicated database integration in a separate stage. Keep FTS5 and the exact path available until acceptance.

## Validation Scope of This Stage

CI's go test ./... compiles the benchmark file and runs ordinary unit tests. GitHub Actions does not run the time-consuming benchmark and therefore produces no performance conclusion. This stage has not run the benchmark on the target Mac, contacted a live Ollama service, or submitted production-hardware p50 / p95 measurements.
