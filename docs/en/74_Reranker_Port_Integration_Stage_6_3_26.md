# Stage 6.3.26: Optional Reranker Port and Retrieval Ranking Integration

## Goal

Introduce a replaceable Reranker contract for Core Retrieval, separating candidate recall / RRF / graph expansion from final ranking. This stage adds no external model binding or network dependency.

## Contract and execution order

- `ports.MemoryReranker` receives the query and candidate Memories, and returns an ordered list of Memory IDs.
- Candidates have already passed route Scope / lifecycle filtering and graph-expansion visibility checks.
- Execution order: Route Recall → RRF → Graph Expansion → Reranker → TopK → Context Bundle.
- When configured, CandidateLimit bounds direct recall. Without a reranker, TopK continues to bound direct recall, preserving the existing retrieval path.

## Safety and failure semantics

A reranker may only reorder the supplied candidates and must return every candidate ID exactly once. Unknown IDs, duplicates, omissions, count mismatches, and underlying errors are returned explicitly. Core preserves candidate metadata such as Score, Depth, MatchedRoutes, and RelationIDs; the reranker cannot reconstruct or alter it.

Without a configured reranker, the existing deterministic ordering remains in effect (RRF / graph score, Importance, UpdatedAt, then ID).

## Validation

- A fake reranker changes candidate order, and TopK truncation / Context Bundle follow that order.
- Route provenance remains intact after reranking.
- Invalid permutations and reranker failures are rejected / propagated.
- Existing retrieval tests without a reranker remain valid.

## Boundary

This stage implements only the Core Port and ranking integration. It does not include a concrete Cross-Encoder / LLM reranker adapter, model downloads, inference-service deployment, or retrieval-quality benchmarks.
