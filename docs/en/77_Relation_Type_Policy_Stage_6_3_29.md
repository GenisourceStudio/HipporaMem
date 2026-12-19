# Stage 6.3.29 — Relation Type Policy

## Goal

Define one static, testable policy for Core Memory Graph relation semantics, endpoint direction, weight bounds, and Graph Expansion traversability.

## Built-in Policy Matrix

| Type | Direction | Graph Expansion | Recommended default weight |
|---|---|---|---:|
| supports | Directed: From supports To | Neighbor lookup both ways | 0.75 |
| contradicts | Symmetric | Both ways | 0.90 |
| supersedes | Directed: From supersedes To | Reverse only: To discovers From | 0.95 |
| refines | Directed: From refines To | Neighbor lookup both ways | 0.75 |
| duplicates | Symmetric | Not traversable | 0.95 |
| derived_from | Directed: From is derived from To | Neighbor lookup both ways | 0.80 |
| related_to | Symmetric | Both ways | 0.50 |

## Rules

- Weight represents relationship strength and is constrained to [0,1] for every built-in type. A zero-weight relation may be stored but never triggers Graph Expansion.
- Recommended defaults are exposed by the static policy but never overwrite an explicitly supplied value; an explicit 0 is not replaced.
- Symmetric endpoints are normalized by Memory ID lexical order before persistence, making A↔B use one canonical storage direction. Directed relations preserve From / To semantics.
- Relation Service normalizes symmetric endpoints before computing the idempotency fingerprint, so a reversed duplicate request replays the same operation.
- Graph Expansion follows the policy's traversal mode. supersedes lets an older target discover its replacing source; duplicates remains available for deduplication / merge semantics but is not a retrieval hop.
- Core Domain, Relation Service, SQLite Repository, Consolidation Request validation, Memory Merge rewiring, and Retrieval Graph Expansion share the policy table. Unknown types fail closed.

## Validation

Tests cover policy completeness for all seven types, weight bounds, symmetric normalization, directed endpoint preservation, reversed-request idempotency, reverse-only Supersedes traversal, and non-traversable Duplicates. GitHub Actions runs go test ./..., go test -race ./..., and go vet ./....
