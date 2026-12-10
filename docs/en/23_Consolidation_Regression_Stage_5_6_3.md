# Stage 5.6.3 — Consolidation Regression Comparison & Quality Gates

**Status:** Initial implementation  
**Dependencies:** Stage 5.6.1 offline dataset and metrics; Stage 5.6.2 evaluation report CLI

## 1. Deliverables

- Compare a baseline report with a candidate report.
- Emit baseline, candidate, absolute delta, relative delta, and regression status for each metric.
- Validate Dataset Version, full dataset fingerprint, calibration bins, total samples, and survivor sample count before comparison.
- Configurable quality gates; the CLI exits with code 2 when any gate fails.
- GitHub Actions CLI smoke test covering report generation, baseline comparison, and gate execution.

## 2. Dataset Identity

Reports now include:

- `dataset_version`: explicit dataset version.
- `dataset_fingerprint`: SHA-256 over the complete Case content in canonical ID order.
- `calibration_bins`: ECE calibration bin count.

Matching version strings alone do not guarantee comparable evaluations. Comparison requires matching versions and fingerprints, as well as matching calibration bins and sample counts. Any mismatch fails fast.

## 3. Metrics and Directionality

| Metric | Preferred direction | Regression |
|---|---|---|
| Action Accuracy | Higher | Candidate < Baseline |
| Target Selection Accuracy | Higher | Candidate < Baseline |
| Survivor Selection Accuracy | Higher | Candidate < Baseline |
| Mutation False Positives | Lower | Candidate > Baseline |
| Mutation False Negatives | Lower | Candidate > Baseline |
| Confidence Brier Score | Lower | Candidate > Baseline |
| Confidence ECE | Lower | Candidate > Baseline |

Relative delta is `(candidate - baseline) / abs(baseline)`. It is omitted when the baseline is zero to avoid division by zero and misleading values.

## 4. CLI Usage

Generate a baseline report:

```bash
go run ./cmd/eval-consolidation \
  -dataset ./dataset.jsonl \
  -predictions ./baseline-predictions.jsonl \
  -calibration-bins 10 \
  -json ./artifacts/baseline.json
```

Evaluate and compare a candidate:

```bash
go run ./cmd/eval-consolidation \
  -dataset ./dataset.jsonl \
  -predictions ./candidate-predictions.jsonl \
  -calibration-bins 10 \
  -baseline ./artifacts/baseline.json \
  -comparison ./artifacts/comparison.json \
  -json ./artifacts/candidate.json
```

Configure quality gates:

```bash
go run ./cmd/eval-consolidation \
  -dataset ./dataset.jsonl \
  -predictions ./candidate-predictions.jsonl \
  -min-action-accuracy 0.90 \
  -min-target-accuracy 0.85 \
  -min-survivor-accuracy 0.90 \
  -max-mutation-fp 1 \
  -max-mutation-fn 1 \
  -max-brier 0.15 \
  -max-ece 0.10 \
  -json ./artifacts/candidate.json
```

All thresholds are optional; an omitted threshold disables that gate. Accuracy thresholds must be within [0,1]. Gates apply to candidate overall metrics. Comparison and gates are complementary: one measures change against a baseline, the other enforces absolute limits.

## 5. CI Strategy and Boundaries

- CI uses the repository's fixed synthetic prediction fixture only to verify CLI execution, report generation, self-comparison, and a passing gate.
- The synthetic fixture does not represent real model quality and must not be treated as a production baseline.
- Real evaluations should use versioned predictions from human annotations or actual providers, then compare across prompt/model upgrades.
- CI does not impose business-quality thresholds on synthetic predictions; this avoids confusing a smoke test with a real model evaluation.
- No real LLM calls, HipporaMem database access or mutation, or Consolidation Plan execution.
- Report JSON adds fingerprint and calibration-bin metadata; reports remain offline artifacts.

## 6. Follow-up Work

- Versioned quality-gate configuration files.
- Slice-level gates by Action / Label.
- Confidence intervals and statistical significance across repeated runs.
- Correlate real Provider latency and token usage with quality, using observed data only.
