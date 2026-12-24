# Stage 5.6.19 — Evaluation Baseline Governance & Reusable Profiles

## Goal

Add auditable baseline management and reusable evaluation policies on top of the unified Run Registry, comparison, and repeated-evaluation layers. The Run Registry records every evaluation execution; a separate Baseline Ledger records only runs explicitly promoted as trusted baselines.

## Immutable Baseline Ledger

- A separate append-only JSONL file using schema `benchmark-baseline-v1`.
- Each record pins a Baseline ID, domain, dataset kind / version / fingerprint, source Run ID, report SHA-256, and promotion timestamp.
- `promote-baseline` accepts only an existing Registry run whose report artifact passes SHA-256 verification.
- Existing Baseline IDs cannot be overwritten or promoted again. To replace a baseline, create a new ID and retain the old record for audit history.
- `verify-baseline` resolves the source Run, checks all provenance and digest fields, and re-verifies the report artifact.
- `compare -baseline-ref` references a promoted Baseline directly and verifies it before comparison.

Default path: `artifacts/memory-evaluation-baselines.jsonl`. Override it with `-baseline-registry`.

### Baseline CLI

```bash
go run ./cmd/eval-registry \
  -command promote-baseline \
  -registry ./artifacts/memory-evaluation.jsonl \
  -baseline-registry ./artifacts/memory-evaluation-baselines.jsonl \
  -baseline-id retrieval-synthetic-v1-2026-12 \
  -run-id retrieval-run-001

go run ./cmd/eval-registry \
  -command list-baselines \
  -baseline-registry ./artifacts/memory-evaluation-baselines.jsonl

go run ./cmd/eval-registry \
  -command verify-baseline \
  -registry ./artifacts/memory-evaluation.jsonl \
  -baseline-registry ./artifacts/memory-evaluation-baselines.jsonl \
  -baseline-id retrieval-synthetic-v1-2026-12

go run ./cmd/eval-registry \
  -command compare \
  -registry ./artifacts/memory-evaluation.jsonl \
  -baseline-registry ./artifacts/memory-evaluation-baselines.jsonl \
  -baseline-ref retrieval-synthetic-v1-2026-12 \
  -candidate-run-id retrieval-run-002
```

## Reusable Evaluation Profiles

A Profile is a standalone JSON policy file using schema `evaluation-profile-v1`. It contains:
- `profile_id`: stable policy identifier.
- `domain`, `dataset_kind`, and optional `dataset_version`: applicability constraints.
- `required_metrics`: metrics that every input report must provide.
- `comparison_gates`: gates for one baseline / candidate comparison.
- `repeated_gates`: mean-quality and stability gates across multiple runs.

Examples:
- `configs/evaluation-profiles/retrieval-synthetic-v1.json`
- `configs/evaluation-profiles/consolidation-synthetic-v1.json`

The permissive 0 / 1 thresholds in these examples are structural and CI smoke-test values, not production quality standards. Real thresholds should be derived from product SLOs, dataset difficulty, and historical distributions.

### Using a Profile

```bash
go run ./cmd/eval-registry \
  -command compare \
  -registry ./artifacts/memory-evaluation.jsonl \
  -baseline-ref retrieval-synthetic-v1-2026-12 \
  -candidate-run-id retrieval-run-002 \
  -profile configs/evaluation-profiles/retrieval-synthetic-v1.json

go run ./cmd/eval-registry \
  -command summarize \
  -registry ./artifacts/memory-evaluation.jsonl \
  -run-ids retrieval-run-002,retrieval-run-003,retrieval-run-004 \
  -profile configs/evaluation-profiles/retrieval-synthetic-v1.json
```

`-profile` and a separate `-gates` file cannot be specified together, avoiding ambiguous gate precedence. The Profile domain, dataset kind, optional dataset version, and required metrics must match every input Run. Dataset fingerprint compatibility remains strictly enforced by the underlying comparison and repeated-evaluation contracts.

## Current Boundaries

- The Baseline Ledger is append-only and has no delete, overwrite, or implicit `latest` pointer.
- A Baseline references an existing Run; it does not copy the report or mutate the source Run.
- Profiles are currently local JSON files; a Profile Registry, signatures, and remote policy distribution are not included.
- Baseline promotion is an explicit operation. CI validates the flow with synthetic fixtures and does not promote production baselines.
- This mechanism does not claim performance guarantees for real models or user data.

## Tests

Coverage includes baseline promotion, duplicate-ID rejection, artifact-tampering detection, provenance verification, profile schema and threshold validation, profile-to-run matching, comparison gates, repeated-evaluation gates, and CI smoke tests for baseline and profile CLI operations.