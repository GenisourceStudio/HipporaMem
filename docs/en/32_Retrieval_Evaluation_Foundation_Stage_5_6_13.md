# Stage 5.6.13 — Shared Benchmark Provenance and Retrieval Evaluation Foundation

## Goal and Scope

This stage begins extracting evaluation capabilities from the Consolidation-specific implementation. The first increment introduces shared benchmark provenance types and an independent Retrieval Evaluation contract with offline ranking metrics.

This stage does not call the real RetrievalService, embedding providers, vector databases, or LLMs. It consumes reproducible JSONL datasets and ranked predictions. A later stage will add a Retrieval Runner that adapts real retrieval results into predictions.

## Shared Dataset Provenance

A new `internal/benchmark` package provides:

- `DatasetKind`: `synthetic` / `human_curated`
- `ValidDatasetKind`
- `ValidateDatasetKind`

Consolidation Evaluation now reuses the shared type while preserving its JSON values and existing call surface. New evaluation domains no longer need to depend on the Consolidation package to express dataset provenance.

## Retrieval Dataset Contract

A new `internal/retrieval/evaluation` package defines:

```json
{"version":"retrieval-v1","case":{"id":"q1","query":"Where is the API design?","relevant_memory_ids":["mem-1","mem-2"]}}
```

Each case contains a stable ID, natural-language query, and set of relevant Memory IDs. Dataset Version must remain consistent within a JSONL file. Case IDs and relevant Memory IDs must be non-empty and unique.

Predictions contain ranked Memory IDs:

```json
{"case_id":"q1","ranked_memory_ids":["mem-2","mem-9","mem-1"]}
```

The evaluator validates one-to-one Query / Prediction coverage, rejects unknown or duplicate cases, and rejects duplicate Memory IDs within a ranked result.

## Metric Definitions

Macro-averaged metrics are computed for each configured K:

- Precision@K: relevant results in the first K divided by K.
- Recall@K: relevant results in the first K divided by the total relevant results for the query.
- HitRate@K: fraction of queries with at least one relevant result in the first K.
- nDCG@K: binary-relevance DCG divided by IDCG.
- MRR: macro average of the reciprocal rank of the first relevant result; a query with no hit contributes zero.

K must be within [1,1000] and values cannot repeat. If fewer than K results are returned, Precision@K still uses K as its denominator, penalizing incomplete result lists.

## Fingerprint and Report

The Dataset Fingerprint is a SHA-256 hash over canonicalized cases: cases are sorted by ID and relevant Memory IDs are sorted lexicographically. Case order and relevant-ID input order therefore do not change the fingerprint.

Reports preserve Dataset Kind, Version, Fingerprint, and metrics. Human-curated describes provenance only; it does not imply that the dataset has passed a human quality review or external certification.

## Test Boundaries and Next Step

Current tests use synthetic fixtures and cover metric calculations, input validation, fingerprint stability, and provenance. The implementation is not yet connected to Core RetrievalService, vector recall, graph expansion, or real user memories.

The next stage should implement a Retrieval Benchmark Runner: load a Manifest, construct retrieval requests, execute the real RetrievalService, collect ranked Memory IDs, and reuse the shared Registry / Report / Comparison lifecycle. Execution must remain read-only and must not write or mutate HipporaMem memories.
