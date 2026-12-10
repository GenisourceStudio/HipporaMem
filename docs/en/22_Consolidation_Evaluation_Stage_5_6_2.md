# Stage 5.6.2 — Consolidation Evaluation CLI and Reports

**Status:** Initial CLI with JSON and Markdown reports  
**Depends on:** Stage 5.6.1 offline dataset and metrics

## 1. Deliverables

- Standalone command at `cmd/eval-consolidation`.
- JSONL prediction loader.
- Overall metrics.
- Metrics grouped by expected action.
- Metrics grouped by label.
- Failure-case listing.
- JSON and Markdown report output.
- Model Provider, Model Version, Prompt Version, and Schema Version metadata.

## 2. Usage

Run against the embedded v1 synthetic fixture:

```bash
go run ./cmd/eval-consolidation \
  -predictions internal/consolidation/evaluation/testdata/predictions_v1.example.jsonl
```

Write both report formats:

```bash
go run ./cmd/eval-consolidation \
  -predictions predictions.jsonl \
  -model-provider openai-compatible \
  -model-version model-snapshot \
  -prompt-version consolidation-prompt-v3 \
  -schema-version decision-v1 \
  -json artifacts/consolidation-report.json \
  -markdown artifacts/consolidation-report.md
```

Use a custom dataset:

```bash
go run ./cmd/eval-consolidation \
  -dataset ./dataset.jsonl \
  -predictions ./predictions.jsonl \
  -markdown ./report.md
```

## 3. Prediction Format

One Prediction JSON object per line:

```json
{"case_id":"C001","action":"create","confidence":0.91}
{"case_id":"C004","action":"merge","target_ids":["memory-002","memory-003"],"survivor_id":"memory-002","confidence":0.84}
```

Exactly one prediction is required for every dataset case. Unknown IDs, duplicate IDs, missing predictions, invalid actions, and out-of-range confidence values fail the run rather than being silently ignored.

## 4. Report Contents

- Overall: Action Accuracy, Target Selection Accuracy, Survivor Selection Accuracy, Mutation FP/FN, Brier, and ECE.
- By Expected Action: slices by annotated action to locate regressions in specific decision types.
- By Label: slices for semantic categories such as duplication, conflict, and scope boundaries.
- Failures: cases with action, target-set, or survivor mismatches, including confidence and labels.
- Experiment: dataset, model, prompt, and schema metadata plus UTC generation time.

## 5. Regression Comparison Contract

When comparing model or prompt versions, use the same Dataset Version, case IDs, and evaluation parameters. Do not compare only aggregate accuracy; inspect Mutation False Positives, merge-survivor errors, and safety-critical label slices.

The example prediction file is only a CLI smoke-test fixture and does not represent real model performance. Fake or manually authored predictions must not be presented as a real provider evaluation. Latency and token usage are not included yet; add them only after reliable observations are collected from a real provider.

## 6. Quality and Boundaries

- Evaluation is offline and makes no LLM requests.
- It does not read or write the HipporaMem database.
- It does not execute Consolidation Plans.
- Failure cases report differences between annotations and predictions; they are not automatic repair instructions.
- Missing predictions fail fast to prevent incomplete samples from inflating metrics.
