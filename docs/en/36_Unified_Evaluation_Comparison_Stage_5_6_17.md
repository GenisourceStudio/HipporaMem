# Stage 5.6.17 — Unified Evaluation Comparison Engine

## Goal

Provide same-domain cross-run comparisons, direction-aware regression detection, and configurable quality gates on top of the shared registry. Experiment management and comparison protocols are unified; domain metric semantics are not.

## Architecture

- `internal/benchmark`: domain-neutral `MetricSnapshot`, `MetricValue`, `CompareSnapshots`, and `EvaluateMetricGates`.
- `internal/retrieval/evaluation`: Retrieval metric adapter.
- `internal/consolidation/evaluation`: Consolidation metric adapter.
- `cmd/eval-registry`: verifies both report SHA-256 digests, checks report provenance against registry metadata, then invokes the matching adapter.

## Comparison Constraints

- Same Domain only.
- Dataset Kind, Dataset Version, and Dataset Fingerprint must match exactly.
- Run IDs must differ.
- Metric names, directions, and sample counts must match.
- A decrease in a higher-is-better metric is a regression; an increase in a lower-is-better metric is a regression.
- Relative Delta is omitted when the baseline is zero.
- Cross-domain comparisons such as Retrieval MRR versus Consolidation Action Accuracy are prohibited.

## Metric Adapters

Retrieval exposes MRR, Precision@K, Recall@K, NDCG@K, and HitRate@K; all are higher-is-better.

Consolidation exposes Action / Target / Survivor Accuracy (higher-is-better), Mutation False Positives / False Negatives, Brier Score, and ECE (lower-is-better). Each metric retains its actual sample population. Survivor accuracy is omitted when no survivor examples exist.

## CLI

```bash
# Compare two runs from the same domain
go run ./cmd/eval-registry \
  -command compare \
  -registry ./artifacts/memory-evaluation.jsonl \
  -baseline-run-id baseline-001 \
  -candidate-run-id candidate-002

# Compare and apply domain-specific quality gates
go run ./cmd/eval-registry \
  -command compare \
  -registry ./artifacts/memory-evaluation.jsonl \
  -baseline-run-id baseline-001 \
  -candidate-run-id candidate-002 \
  -gates ./quality-gates.json
```

Quality gate JSON maps metric names to `min` / `max` thresholds, for example:

```json
{
  "mrr": { "min": 0.8 },
  "ndcg_at_10": { "min": 0.75 },
  "confidence_ece": { "max": 0.1 }
}
```

Maintain gate files independently per Domain. When a gate fails, the CLI prints the comparison and failed gates, then exits non-zero. Unknown metrics, invalid thresholds, and incomplete metric contracts fail closed.

## Tests and Boundaries

Coverage includes metric direction, regression detection, cross-domain rejection, dataset provenance mismatch, quality gates, both domain adapters, and registry-backed end-to-end comparison. CI adds a unified CLI smoke test using the Consolidation fixture.

This stage does not rewrite existing report formats, infer metric directions, rank across domains, or write evaluation data into the HipporaMem memory database.
