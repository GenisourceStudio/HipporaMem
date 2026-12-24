# Stage 6.3.28 — Source-aware Memory Merge

## Goal

Complete source preservation and graph rewiring for Core Consolidation Merge. Canonical Memories, relations, and the Operation Ledger must commit atomically in one SQLite Unit of Work.

## Implementation

- Adds Memory.SourceRefs while retaining SourceRef as the compatibility primary source. Core schema v4 adds source_refs_json and backfills each existing source_ref into a one-item source set.
- Merge aggregates source references in stable target-ID order, de-duplicates them, and never replaces a non-empty survivor primary source. Archived Memories retain their own source sets.
- Before any write, Merge reads all incoming and outgoing relations for every target and computes the complete rewire plan.
- Every relation endpoint that refers to a merged Memory is redirected to the survivor. Relations internal to the merge set become self-loops and are removed.
- When multiple edges collapse to the same directed endpoint/type key, compatible edges are collapsed only when weights match and metadata keys do not conflict. Non-conflicting metadata is combined and the earliest relation record is retained deterministically. Weight or same-key metadata conflicts produce a persisted needs_review result without changing Memories or relations.
- On success, source aggregation, survivor update, duplicate archival, relation replacement, and Operation Ledger append occur in the same transaction.
- Idempotent replay resolves the Operation Ledger before revision checks, so relations are not rewired twice. NeedsReview decisions and their reasons are replayable. Vector derived-index synchronization remains post-commit and can be repaired by retrying the same request.

## Conflict Boundary

Core detects revision / Scope / lifecycle changes and deterministic conflicts created by relation rewiring. Semantic fact conflicts must be explicitly identified by the upstream Consolidation Planner through the Conflict action; Core does not call an LLM or infer semantic contradictions inside the storage transaction.

## Validation

Tests cover source persistence and de-duplication, FTS reads, incoming/outgoing relation rewiring, internal self-loop removal, compatible edge collapse, fail-safe relation metadata conflicts, needs_review replay, and atomicity. GitHub Actions runs go test ./..., go test -race ./..., and go vet ./....
