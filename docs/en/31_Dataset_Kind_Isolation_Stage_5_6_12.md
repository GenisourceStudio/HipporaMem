# Stage 5.6.12 — Synthetic / Human-curated Benchmark Isolation

## Goal

Propagate Dataset Kind end to end through Benchmark Manifest, Evaluation Report, Experiment Registry, and Comparison. This prevents accidental mixing of Synthetic Benchmark results and Human-curated Gold Benchmark results.

## Dataset Kinds

Two values are supported:

- `synthetic`: generated data, test fixtures, or embedded demo datasets.
- `human_curated`: a Gold Dataset built through human annotation and adjudication with traceable provenance.

Gold Releases are always `human_curated`. This category describes data provenance; it is not a sample-count claim, quality grade, or external certification.

## Manifest

For the embedded synthetic dataset, the Runner records `synthetic` automatically:

```json
{
  "version": "v1",
  "runs": [
    {
      "id": "synthetic-baseline",
      "predictions_path": "./predictions.jsonl"
    }
  ]
}
```

For an external dataset, `dataset_kind` is mandatory and must be explicit:

```json
{
  "version": "v1",
  "runs": [
    {
      "id": "gold-baseline",
      "dataset_kind": "human_curated",
      "dataset_path": "./gold-dataset.jsonl",
      "predictions_path": "./gold-predictions.jsonl"
    }
  ]
}
```

A manifest with an external dataset and a missing or invalid kind is rejected. The embedded fixture cannot be declared `human_curated`.

## Report and Registry

Every JSON / Markdown Report and Repeated-run Summary displays `dataset_kind`. Repeated-run Summary also rejects reports with mixed kinds. The append-only JSONL Experiment Registry stores it as a dedicated field and validates it when loading entries.

When loading a registered report, the Registry verifies Dataset Kind, Version, and Fingerprint against the report. Any mismatch is treated as a metadata integrity error.

## Comparison Isolation Rules

`CompareReports` and `CompareRegisteredRuns` only compare reports with the same Dataset Kind:

- synthetic ↔ synthetic: allowed, subject to matching Dataset Version, Fingerprint, sample counts, and Calibration Bins.
- human_curated ↔ human_curated: allowed, subject to matching dataset identity and evaluation configuration.
- synthetic ↔ human_curated: rejected; no metric deltas are computed.

This rule does not replace fingerprint validation. Different datasets of the same kind still cannot be compared directly.

## Single-run CLI Evaluation

The embedded dataset is automatically classified as synthetic. When using an external `-dataset`, pass one of:

```bash
-dataset-kind synthetic
```

or:

```bash
-dataset-kind human_curated
```

## Test Boundaries

Tests cover missing Dataset Kind, human-curated provenance propagation, Registry persistence, missing/invalid kind rejection, and cross-kind comparison rejection. CI uses synthetic fixtures; this does not imply that a real human-curated annotation dataset already exists.
