# Stage 5.6.15 — Unified Memory Evaluation Registry

## Goal

Introduce a shared experiment index across Evaluation Domains. Consolidation and Retrieval retain their own datasets, metrics, report schemas, and quality gates. What is unified is run provenance, report artifact integrity, and the registry entry point—not a forced common metric schema.

## Shared Run Record

A new `internal/benchmark` package provides:

- `RunRecord`: domain-neutral experiment record.
- `RegistrySchemaVersion`: registry schema version.
- `LoadRegistry`: load JSONL and validate structure, provenance, and unique run IDs.
- `AppendRunRecord`: append after verifying the report SHA-256.
- `VerifyReportArtifact`: reread a report and verify its SHA-256.
- `SHA256`: shared digest helper.

Each record contains Run ID, Evaluation Domain, Dataset Kind / Version / Fingerprint, Runner Version, UTC timestamp, report path, and SHA-256.

Current domains are `retrieval` and `consolidation`. The registry does not parse domain metrics or compare Retrieval and Consolidation scores directly.

## Append and Integrity Rules

- Run IDs must be unique within a registry.
- Dataset Kind must be `synthetic` or `human_curated`.
- Dataset Version, Fingerprint, Runner Version, and Report Path are required.
- Report SHA-256 must be a valid 64-character hexadecimal digest.
- The report must exist and match its digest before append.
- The registry is JSONL append-only; no overwrite or delete API is provided.
- Loading rejects the entire registry if a duplicate Run ID or invalid record is found.

This is content-integrity verification, not a digital signature. It cannot prevent an actor with write access to both the registry and report from rewriting both. The current implementation also does not promise a cross-process global uniqueness lock.

## Domain Integration

### Retrieval

`cmd/eval-retrieval` adds:

```bash
go run ./cmd/eval-retrieval \
  -manifest ./benchmarks/retrieval-v1.json \
  -dataset ./benchmarks/retrieval-v1.jsonl \
  -db ./data/hippora.db \
  -out ./artifacts/retrieval-run.json \
  -run-id retrieval-exp-001 \
  -registry ./artifacts/memory-evaluation.jsonl
```

`-run-id` and `-registry` must be supplied together. Registry use requires `-out`. Existing report files are never overwritten.

### Consolidation

`RunBenchmarkManifest` accepts an optional shared registry path. Existing three-argument calls and the legacy Consolidation-specific registry remain compatible. Supplying a fourth argument additionally publishes a `consolidation` Run Record to the shared registry.

Use a separate file for the shared registry; do not mix it with the legacy Consolidation-specific registry.

## Design Boundaries

- Domain metric definitions remain separate.
- Different Dataset Kinds are not mixed in one dataset comparison.
- No cross-domain score ranking is introduced.
- Historical reports and legacy registry formats are not rewritten.
- Report artifact SHA-256 detects file changes.
- This stage provides shared registry primitives and write integration for both domains; a unified Comparison / Query API is deferred.

## Tests

Coverage includes cross-domain records, Synthetic / Human-curated provenance, duplicate Run IDs, invalid Dataset Kinds, report tampering detection, and a Consolidation Runner integration test that publishes to the shared registry.
