# Memory Consolidation — Stage 5.2 Candidate Matching

**Status:** Core Retrieval is adapted to the Consolidation Matcher port.  
**Scope:** Exact Scope, bounded TopK, direct retrieval results, and lifecycle revalidation.

## 1. Goal

Stage 5.2 connects the Matcher Port from Stage 5.1 to the existing Core Retrieval service. It only recalls potentially related memories; it does not perform semantic deduplication, LLM adjudication, or writes.

## 2. Architecture

```text
MemoryCandidate
      |
      v
Consolidation Matcher
      |
      v
Core Retrieval Service
  | FTS5
  | optional Vector
  | RRF
      |
      v
Exact-Scope Active Matches
```

The adapter lives in `internal/consolidation/adapters/coreretrieval`. It depends on the Core Retrieval application interface; Core does not depend on Consolidation.

## 3. Retrieval Rules

- Use candidate Memory `Content` as the query.
- Pass exactly one complete Scope per request; never combine Personal, Project, or Agent-private scopes.
- Retrieve Active memories only; exclude Archived and Deleted.
- Require `Limit` within 1–50.
- Set Core Retrieval TopK to Limit and CandidateLimit to Limit × 5.
- Reuse configured FTS5 / optional Vector / RRF routes.
- Disable graph expansion: relation neighbors are not direct semantic matches for the candidate.
- Revalidate Scope, Status, and ID on returned items; deduplicate and cap at Limit.

## 4. Safety Boundary

Core Retrieval still enforces its own Scope and lifecycle filters; Matcher applies a second boundary check. Matcher is a candidate generator, not an authorization boundary and not a duplicate, update, or conflict classifier.

Retrieval failures are returned to the caller rather than silently converted into empty results. This avoids treating infrastructure failure as “no similar memory found.”

## 5. Tests

- SQLite FTS5 integration tests verify exact Scope and Active-only behavior.
- Graph neighbors are not mistaken for direct matches.
- Fake Retriever tests verify request constraints, duplicate filtering, and error propagation.
- Limit bounds and candidate validation are tested.

## 6. Non-goals

- LLM Adjudicator and prompts.
- Automatic execution thresholds.
- Memory update, merge, or relation writes.
- New database tables, indexes, or retrieval algorithms.
- Changes to the existing Agent write path.

## 7. Next Stage

**Stage 5.3 — LLM Adjudication:** pass a candidate and its bounded match set to a provider-neutral Adjudicator, use structured output, and validate it through domain contracts. Model output must never directly trigger Core writes.
