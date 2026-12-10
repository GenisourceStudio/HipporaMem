# Stage 5.6.4 — Slice Quality Gates & Repeated-Run Statistics

**Status:** Initial implementation  
**Dependencies:** Stages 5.6.1–5.6.3: offline evaluation, reports, baseline comparison, and overall quality gates

## 1. Goal

Overall metrics can hide quality problems in specific decision categories. This stage adds independently configurable gates for Expected Action and Label slices, plus mean, sample standard deviation, and two-sided 95% Student-t confidence intervals across repeated runs on the same dataset.

## 2. Slice Quality Gates

The CLI adds `-slice-gates`, which reads a JSON configuration:

```json
{
  "by_expected_action": {
    "merge": {
      "min_action_accuracy": 0.95,
      "min_target_selection_accuracy": 0.90,
      "min_survivor_selection_accuracy": 0.95,
      "max_mutation_false_positives": 0
    },
    "noop": {
      "min_action_accuracy": 0.98,
      "max_mutation_false_positives": 0
    }
  },
  "by_label": {
    "high_risk": {
      "min_action_accuracy": 0.98,
      "max_mutation_false_positives": 0
    }
  }
}
```

Run:

```bash
go run ./cmd/eval-consolidation \
  -predictions ./predictions.jsonl \
  -slice-gates ./quality-gates.json \
  -json ./artifacts/report.json
```

Rules:
- Gates are enabled only for explicitly configured slices.
- The same seven metrics supported by overall gates are available.
- Unknown Action or Label references fail fast so typos cannot silently disable gates.
- Any failed slice gate makes the CLI exit with code 2.
- Slice gates complement, rather than replace, overall quality gates.

## 3. Repeated-Run Statistics

The input is a JSON array containing multiple previously generated Report JSON objects. All reports must share Dataset Version, Dataset Fingerprint, Calibration Bins, total sample count, and survivor sample count.

```bash
# reports.json is an array of reports from independent runs
go run ./cmd/eval-consolidation \
  -predictions ./candidate-run.jsonl \
  -repeated-reports ./reports.json \
  -repeated-summary ./artifacts/repeated-summary.json
```

For each overall metric, the summary contains:
- Runs / Samples: number of repeated runs.
- Mean: across-run mean.
- Std Dev: sample standard deviation.
- Min / Max: observed minimum and maximum.
- CI95 Lower / Upper: two-sided 95% confidence interval for the mean using Student's t distribution.

At least two reports are required. Reports from different datasets or evaluation parameters cannot be combined.

## 4. Statistical Interpretation and Limitations

- The interval describes uncertainty in the mean across repeated runs; it is not a binomial confidence interval for a single run's accuracy.
- Runs must be independent experiments. Duplicating the same report does not provide statistical evidence.
- This is descriptive across-run statistics; it does not perform paired bootstrap, hypothesis testing, or causal claims about model superiority.
- Small datasets and few repetitions produce wide intervals. Do not interpret the mean without considering the interval.
- Slice gates currently apply to a single candidate report. Repeated statistics summarize overall metrics and do not aggregate slices across runs.
- Real model-quality evaluation still requires human annotations or predictions from an actual provider. The repository's synthetic fixture is only for CI smoke tests.

## 5. CI and Safety Boundaries

- CI should verify slice-gate parsing, passing slice gates, repeated-report aggregation, and rejection of mismatched datasets.
- No real LLM calls, HipporaMem database access or mutation, or Consolidation Plan execution.
- Synthetic results must not be presented as model-quality conclusions.
