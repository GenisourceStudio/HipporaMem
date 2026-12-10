# Stage 5.6.7 — Consolidation Benchmark Dataset Governance

## Goal

Add auditable governance primitives for offline consolidation evaluation datasets. This package operates on evaluation files only: it does not call an LLM, access the primary HipporaMem database, or execute consolidation plans.

## Capabilities

- **Structural validation**: validate version, non-empty cases, unique stable Case IDs, actions, descriptions, and labels.
- **Distribution report**: report case count, Expected Action and Label distributions, and a canonical Dataset Fingerprint.
- **Version diff**: classify cases by stable ID as added, removed, changed, or unchanged.
- **Deterministic split**: assign cases to Train / Validation / Test using SHA-256(seed + Case ID). Identical input and seed produce identical, disjoint splits without dropping cases.

## API

`ValidateDataset(dataset)` returns a governance report; `DiffDatasets(from, to)` returns a version diff; `SplitDataset(dataset, seed, train, validation, test)` returns three datasets.

## Governance Rules

1. Dataset Version is explicitly maintained; it is never inferred from a filename.
2. Case ID is the stable cross-version identity. Preserve it when updating annotations.
3. Dataset Fingerprint identifies exact content and does not replace the version.
4. The split is reproducible engineering partitioning, not stratified sampling; small datasets may yield empty partitions.
5. Synthetic fixture scores must not be presented as real model capability. Production benchmarks should retain annotation provenance, review history, and adjudication notes.
6. Evaluation files containing real user memories remain local by default and must not be committed to Git.

## Annotation Guidelines

- Expected Action must use a supported Action enum.
- Expected Target IDs represent the complete, duplicate-free target set; Create / Noop cases must not declare targets.
- Expected Survivor ID is set only when survivor selection applies.
- Labels are stable, enumerable short tags and cannot repeat within a case.
- Description provides adjudication context without leaking the expected answer.

## Scope

This stage provides reproducible validation, diff, and split APIs. It does not generate labels, perform semantic deduplication, claim stratified sampling, or manage a remote dataset registry.
