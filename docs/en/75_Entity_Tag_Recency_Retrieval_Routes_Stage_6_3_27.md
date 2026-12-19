# Stage 6.3.27 — Entity / Tag / Recency Retrieval Routes

## Goal

Add structured-metadata and temporal recall to the existing FTS5, Vector, Graph Expansion, RRF, and optional Reranker pipeline without changing canonical Memory storage.

## Implementation

- Entity Route: case-insensitive substring matching against values in Memory.Entities.
- Tag Route: case-insensitive substring matching against values in Memory.Tags.
- Recency Route: descending LastAccessedAt; UpdatedAt is the fallback for never-accessed Memories. Query text does not filter this route.
- All routes return Memory candidates to the existing rank-based RRF fusion; raw scores from different routes are never compared.
- SQLite applies VisibleScopes and Active / optionally Archived lifecycle filters before the candidate limit. Deleted Memories are always excluded. Core repeats visibility checks before fusion.
- The local Orchestrator registers all three metadata routes by default. The Vector Route remains explicitly configuration-gated.

## Boundaries

Entity / Tag routes perform substring matching over stored metadata; they do not provide entity resolution, synonym expansion, or knowledge-graph entity extraction. Recency provides temporal recall, not semantic relevance.

## Validation

GitHub Actions runs go test ./..., go test -race ./..., and go vet ./.... Tests cover metadata matching, recency ordering, Scope / lifecycle isolation, and RRF provenance.
