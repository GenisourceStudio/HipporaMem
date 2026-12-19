# Stage 6.3.32 — Live Ollama + HNSW Retrieval Evaluation

## Goal

Advance the Stage 6.3.31 synthetic-vector prototype to evaluation with real Ollama Embeddings. Adds a read-only command that compares Exact SQLite Vector Route and HNSW Route using the same query embedding, reporting retrieval quality, query latency, HNSW rebuild time, and process-memory metrics.

This stage does not backfill vectors, mutate Core Memories, rebuild/delete persistent vectors, or switch the default retrieval path. A real Ollama model, real corpus size, and M2 Pro measurements must still be run locally.

## Ollama Native API Alignment

- Embedding requests now use Ollama's native `POST /api/embed` endpoint. Request fields are model / input; response fields include model / embeddings / total_duration / load_duration / prompt_eval_count.
- A single-input Embed request must return exactly one non-empty vector. A returned model identifier that conflicts with the requested model is rejected.
- Keeps `/api/tags` Manifest Digest resolution and post-inference Digest verification, preventing a mutable tag from writing new weights into an old Model ID namespace.
- Vector dimension is not hard-coded. The Embedder records the dimension returned by the first successful embedding. Persistent namespaces remain model name + Manifest Digest.

## Evaluation Command

Added:

    go run ./cmd/eval-vector-ann \
      -db /path/to/hippora-core.db \
      -dataset /path/to/retrieval-dataset.jsonl \
      -dataset-kind human_curated \
      -ollama-url http://127.0.0.1:11434 \
      -model nomic-embed-text \
      -scope project:my-project \
      -top-k 10 \
      -cutoffs 1,5,10 \
      -out /path/to/vector-ann-report.json

Repeat `-scope` for multiple Visible Scopes. `personal` has no ID; Project / Agent Private use `project:<id>` / `agent_private:<id>`. Other options include `-include-archived`, `-hnsw-m`, `-hnsw-level-probability`, `-hnsw-ef-search`, `-min-similarity`, and `-timeout`.

The database must already contain current vectors for the exact Ollama Manifest Digest. If it only has LexVec vectors, vectors from another model version, or no vectors for that model, the command fails closed; it never silently embeds the entire Memory corpus.

Core SQLite and Vector Index are both opened read-only. Evaluation does not mutate the database or write raw queries, Memory content, or Memory IDs into the report. Report files use exclusive creation with mode 0600 and never overwrite an existing file.

## Comparison Method

- Each Query is embedded exactly once by real Ollama. Exact and HNSW share this vector, avoiding model-inference time and variation in Recall / index latency comparison.
- Query Embedding, Exact Search, and HNSW Search are timed separately per Query; p50 / p95 / p99 / mean are reported.
- HNSW cold-start rebuild is timed independently. The report records Model Vector Count, Visible Vector Count, vector dimensions, HeapAlloc / HeapInuse / HeapSys / TotalAlloc, and process MaxRSS where supported.
- Exact and HNSW are each evaluated against the dataset's human-labeled Relevant Memory IDs using MRR, Recall@K, NDCG@K, Precision, and HitRate.
- Exact Top-K is also used as per-query ground truth to calculate HNSW Recall@K, MRR, and NDCG against exact results. If Exact returns no candidates for a query, that query contributes zero to ANN-vs-Exact metrics.
- Evaluation is constrained by the configured Visible Scopes and lifecycle filter. Run and archive separate experiments for one Scope, multiple Scopes, Active-only, and IncludeArchived.

## Important Boundaries

- Reported p50 / p95 are per-query Index Search durations. They include SQLite reads and Core Memory revalidation but exclude Query Embedding, whose distribution is separate.
- HNSW rebuild time includes SQLite Vector Snapshot reads, payload decoding, and in-memory graph construction; it does not call Ollama.
- MaxRSS is the process historical peak, normalized to bytes on macOS and Linux. Heap metrics are Go Runtime readings. They are not an exact profile of HNSW node memory.
- Heap / RSS are sampled immediately before and after HNSW Open. Other goroutines, caches, and SQLite page cache can affect process-level readings.
- CI validates the Ollama native API protocol stub, read-only database evaluation flow, metrics, and CLI flags. CI does not start live Ollama and does not produce real-model quality or performance results.
- HNSW remains non-default. Only after Recall@10 ≥ 0.95, zero Scope / lifecycle leakage, and at least 2x Query p95 improvement at 100k are demonstrated should a separate stage consider switching the default path.

## M2 Pro Synthetic-Vector Comparison

The user ran the Stage 6.3.31 Exact / HNSW benchmark on Apple M2 Pro (darwin/arm64). Five-run medians:

| Vectors | Exact | HNSW | Speedup |
|---:|---:|---:|---:|
| 1k | 6.660 ms | 0.387 ms | 17.2x |
| 5k | 34.874 ms | 0.533 ms | 65.4x |
| 10k | 69.743 ms | 0.629 ms | 111.0x |

At 10k, Exact allocates 34.85 MB / 171,040 allocs; HNSW allocates about 194 KB / 2,294 allocs. These figures describe steady-state search over a deterministic 128-dimensional single-Scope fixture, not real Ollama vectors or 100k acceptance.

### Current workspace check: local steady-state fixture

On the same Apple M2 Pro (darwin/arm64, 12 logical cores, Go 1.27.1), the repository benchmark suite was run without real Ollama, user sessions, or a user Core database. The table contains the median of three samples per cell (short 3-run samples; iteration counts vary by scale and this is not a high-confidence production benchmark):

| Vectors | Exact ns/op | HNSW ns/op | Ratio Exact/HNSW |
|---:|---:|---:|---:|
| 1,000 | 7,113,491 | 407,595 | 17.45x |
| 5,000 | 37,167,952 | 561,847 | 66.15x |
| 10,000 | 75,208,653 | 663,239 | 113.40x |

Reproduce: `go test ./internal/adapters/vectorroute -run '^$' -bench '^Benchmark(SQLiteVectorRouteExactSearch|HNSWVectorRouteSearch)$' -benchmem -count=3 -benchtime=200ms`. The benchmark's n varies with benchtime; expanded 100k, precision, Scope-isolation, and admission tests remain unfinished.

### Real-data HNSW cold-start observation (not recall quality)

Two read-only HNSW `Open` runs on the populated real Core database (4,334 `nomic-embed-text` vectors, default HNSW parameters): cold start about 9.29 s / 9.22 s; Go HeapAlloc delta about 116 MB / 65 MB (process-level deltas, **not** a stable memory profile or performance acceptance). This is a local real-data observation; Recall/MRR/NDCG and an independent human-labeled set were not measured, so HNSW admission and the default-path switch remain unmet.

## Official API

- https://docs.ollama.com/api/embed
- https://ollama.com/blog/embedding-models


## RET-009 large-scale benchmark (10k/50k/100k, 2026-12-17)

Added `internal/adapters/vectorroute/ann_scale_benchmark_test.go`: `BenchmarkRetExpr009Exact` / `BenchmarkRetExpr009HNSW` (`HIPPORA_ANN_SCALE` overrides sizes; default 10k/50k/100k). Environment: Apple M2 Pro (darwin/arm64, 12 logical cores, Go 1.27.1); fixture: deterministic 128-dim SHA-256 bag-of-words embedding (`annBenchmarkEmbedder`), single project scope, `Limit=10`, in-memory SQLite. **Synthetic-vector performance benchmark, NOT semantic quality, NOT Ollama embedding, and NOT HNSW admission.**

Median ns/op over 3 runs (benchtime=1x):

| vectors | Exact ns/op | HNSW ns/op | speedup |
|---:|---:|---:|---:|
| 10,000 | 73,274,125 | 911,375 | 80.4x |
| 50,000 | 366,962,542 | 1,312,083 | 279.7x |
| 100,000 | 743,023,792 | 1,460,500 | 508.7x |

Alloc (median): Exact 10k 34.85 MB / 171,044 allocs, 50k 176.3 MB / 851,143, 100k 353.0 MB / 1,701,276; HNSW 10k 192 KB / 2,330, 50k 298 KB / 3,153, 100k 330 KB / 3,458. HNSW build wall: 4.79s / 35.25s / 79.5s; seed+embed: 1.4s / 7.2s / 14.7s. Reproduce: `HIPPORA_ANN_SCALE=10000,50000,100000 go test ./internal/adapters/vectorroute -run '^$' -bench '^BenchmarkRetExpr009' -benchmem -count=3 -benchtime=1x -timeout 240m`. Caveats: single-op, 3 samples, no p95 (no per-query distribution); plain `go test` skips benchmarks.