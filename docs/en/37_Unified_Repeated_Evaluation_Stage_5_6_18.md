# Stage 5.6.18 — Unified Repeated Evaluation & Stability Gates

## Goal

Promote repeated-run aggregation from a Consolidation-specific capability to the shared benchmark layer. Retrieval and Consolidation retain their own metric adapters while sharing one repeated-run protocol, statistical summary, and stability-gate contract.

## Statistical contract

- At least two distinct run IDs are required.
- All runs must belong to the same domain.
- Dataset Kind, Dataset Version, and Dataset Fingerprint must match exactly.
- Metric names, directions, and per-run sample counts must match.
- Each metric reports its mean, sample standard deviation, minimum, maximum, and two-sided 95% Student-t confidence interval.
- Coefficient of Variation is calculated as sample standard deviation divided by the absolute mean. It is omitted when the mean is zero.
- Metric direction is preserved; unrelated metrics are never averaged together.

## Registry and artifact integrity

eval-registry summarize resolves exact run IDs from the shared Registry. Every report must pass SHA-256 verification before it is read. Domain adapters convert reports into MetricSnapshots, and the shared benchmark layer validates dataset provenance and metric contracts. Missing, duplicate, or mismatched runs fail the entire operation.

## CLI

```bash
go run ./cmd/eval-registry \
  -command summarize \
  -registry ./artifacts/memory-evaluation.jsonl \
  -run-ids baseline-001,repeat-002,repeat-003

go run ./cmd/eval-registry \
  -command summarize \
  -registry ./artifacts/memory-evaluation.jsonl \
  -run-ids baseline-001,repeat-002,repeat-003 \
  -gates ./repeated-quality-gates.json
```

Example repeated quality gates:

```json
{
  "mrr": {
    "min_mean": 0.8,
    "max_std_dev": 0.03,
    "max_coefficient_of_variation": 0.05
  },
  "confidence_ece": {
    "max_mean": 0.1
  }
}
```

Supported fields:
- min_mean / max_mean: lower and upper bounds for the across-run mean.
- max_std_dev: maximum across-run sample standard deviation.
- max_coefficient_of_variation: maximum relative variation; evaluation fails closed when the mean is zero.

When a gate fails, the CLI still emits the full summary and failure details, then exits with a non-zero status.

## Relationship to existing Consolidation repeated evaluation

The existing Consolidation SummarizeRepeatedReports remains unchanged because it includes domain-specific report and parameter constraints. This stage provides a shared Registry-based repeated-run protocol without importing Consolidation-specific types into internal/benchmark.

## Tests and limitations

Tests cover mean, sample standard deviation, Student-t intervals, CV, provenance rejection, duplicate run IDs, metric-contract mismatch, quality gates, and the Registry-backed CLI. CI uses synthetic fixtures; this does not claim validation against real user data or real model executions.