# Stage 5.6.16 — Unified Evaluation Query & Artifact Verification

## Goal

Add stable query entry points and report-integrity verification to the shared Memory Evaluation Registry. This stage does not change the Registry JSONL schema and does not read or mutate the HipporaMem memory database.

## API

New `internal/benchmark/query.go` provides:

- `RunFilter`: filters by Domain, Dataset Kind, Dataset Version, and Runner Version.
- `QueryRegistry`: fully validates the registry and returns records in stable RecordedAt / RunID order.
- `FindRun`: resolves an exact unique Run ID.
- `InspectRun`: verifies the report SHA-256 before returning a successful inspection.

Empty filter fields are ignored. A supplied Dataset Kind must be `synthetic` or `human_curated`. Query fails closed on malformed registry data; it never silently skips invalid lines or returns partial results.

## CLI

New `cmd/eval-registry`:

```bash
# List all experiments
go run ./cmd/eval-registry -registry ./artifacts/memory-evaluation.jsonl

# Filter by domain and dataset version
go run ./cmd/eval-registry -command list -domain retrieval -dataset-version retrieval-v1

# Inspect a run and verify its report
go run ./cmd/eval-registry -command inspect -run-id retrieval-exp-001

# Verify only (the output also includes the verification status)
go run ./cmd/eval-registry -command verify -run-id retrieval-exp-001
```

## Safety and Boundaries

- Inspect / Verify recomputes the report SHA-256 before returning success.
- Missing reports or digest mismatches return an error; no successful verification result is emitted.
- No registry mutation, deletion, or overwrite command is provided.
- Retrieval and Consolidation metrics are not conflated and no cross-domain ranking is performed.
- This stage provides unified Query / Inspect / Verify. Domain metric adapters, same-domain comparison, and regression gates evolve independently.

## Tests

Coverage includes multi-field filtering, deterministic ordering, run lookup, missing runs, artifact tampering, and invalid Dataset Kind filters.
