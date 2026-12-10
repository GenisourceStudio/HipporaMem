# Stage 5.6.20 — Unified Evaluation Release Decision Engine

## Goal

Combine Baseline Governance, regression comparison, repeated evaluation, and quality gates into one release decision. The engine emits exactly one of three statuses:

- `APPROVED`: evidence is sufficient and every enabled gate passes.
- `REJECTED`: a regression is detected or a quality threshold is explicitly violated.
- `INCONCLUSIVE`: evidence is insufficient to safely approve or reject.

Missing or insufficient evaluation evidence is never treated as a pass.

## Decision Flow

1. Verify the immutable Baseline, its source Run, and its report artifact.
2. Compare every candidate Run against the same Baseline, verifying dataset provenance and artifact digests.
3. Apply Profile required metrics, comparison gates, and repeated-evaluation gates.
4. Aggregate candidate runs and calculate 95% Student-t confidence intervals.
5. Require domain, dataset kind, version, and fingerprint to agree across all comparison and repeated-evaluation evidence.
6. Apply the Release Policy and return a structured decision with reasons.

## Release Policy

A Profile may declare `min_repeated_runs`, `min_samples_per_run`, `reject_on_regression`, and direction-aware `confidence_gates` over 95% confidence intervals.

- Higher-is-better: the CI95 lower bound must meet Min to pass. An interval entirely below Min is rejected; an interval crossing Min is inconclusive.
- Lower-is-better: the CI95 upper bound must not exceed Max to pass. An interval entirely above Max is rejected; an interval crossing Max is inconclusive.

Insufficient samples, too few repeated runs, a confidence interval crossing its threshold, or a missing confidence metric produces Inconclusive. Explicit regressions and quality-gate failures produce Rejected.

## CLI

```bash
go run ./cmd/eval-registry \\
  -command release \\
  -registry ./artifacts/memory-evaluation.jsonl \\
  -baseline-registry ./artifacts/memory-evaluation-baselines.jsonl \\
  -baseline-ref retrieval-synthetic-v1-2026-12 \\
  -run-ids retrieval-run-002,retrieval-run-003,retrieval-run-004 \\
  -profile configs/evaluation-profiles/retrieval-synthetic-v1.json
```

The JSON result contains `status`, `reasons`, `comparisons`, `repeated_runs`, and `confidence_assessments`. Both `REJECTED` and `INCONCLUSIVE` exit non-zero so CI cannot treat uncertainty as success. The decision engine never promotes a Baseline automatically and never mutates the Registry.

## CI and Test Boundaries

CI uses synthetic consolidation fixtures to validate the complete Baseline → Comparison → Repeated Evaluation → Release Decision path. Unit tests cover all three outcomes, regression rejection, insufficient sample counts, confidence-interval overlap, and higher-is-better / lower-is-better handling.

These results validate the synthetic data path and engineering logic only. They do not establish quality claims for real user memories, real models, or production data.
