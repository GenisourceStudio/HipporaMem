# Stage 5.6.1 — Consolidation Decision Evaluation Baseline

**Status:** Initial offline evaluation harness  
**Scope:** Action classification, target selection, write/skip errors, and confidence calibration

## 1. Goal and Boundaries

This stage establishes versioned, repeatable data and metrics for consolidation adjudication. The evaluator is pure Go, offline, deterministic, and does not call an LLM, connect to a database, or execute plans.

The initial dataset contains manually authored synthetic cases only. It contains no user sessions or real personal memories. It is a smoke-test baseline for the harness, not a model-quality benchmark or a production accuracy claim.

## 2. Decision Labels

All currently supported domain actions are covered:

- `create`: create a new memory.
- `update`: update one target memory.
- `merge`: merge multiple targets with an explicit survivor.
- `relate`: create one or more relations.
- `noop`: perform no write.
- `conflict`: defer mutation because the evidence conflicts.

Cases may include expected target IDs, expected survivor ID, and labels for slice-based analysis. Target IDs are order-insensitive, but the sets must match exactly. Merge survivor selection is scored separately.

## 3. Dataset Format

The dataset is JSONL, one case per line. The first line may declare the dataset version:

```json
{"version":"v1","case":{"id":"C001","description":"new fact","expected_action":"create","labels":["safe_create"]}}
{"case":{"id":"C002","description":"duplicate","expected_action":"noop","labels":["avoid_write"]}}
```

The initial fixture is at `internal/consolidation/evaluation/testdata/consolidation_v1.jsonl`. New cases must use synthetic data, unique IDs, explicit expected actions, and interpretable labels.

## 4. Metrics

| Metric | Definition |
|---|---|
| Action Accuracy | Exact match between predicted and annotated action |
| Target Selection Accuracy | Exact set match of predicted and annotated target IDs |\n| Survivor Selection Accuracy | Exact survivor match for merge cases with a survivor annotation |
| Mutation False Positive | Expected Noop/Conflict but predicted Create/Update/Merge/Relate |
| Mutation False Negative | Expected mutation/relation but predicted Noop/Conflict |
| Brier Score | Mean squared confidence error for the binary outcome “action is correct” |
| ECE | Weighted absolute gap between mean confidence and observed accuracy across confidence bins |

Brier Score and ECE calibrate the probability that the action is correct. They do not calibrate factual confidence or memory-content confidence. ECE currently uses equal-width bins; reports must include sample and bin counts.

## 5. Experiment Metadata

Every model evaluation should record at least:

- Dataset Version
- Model Provider / Model Version
- Prompt Version
- Schema Version
- Run timestamp and sample count
- Action Accuracy / Target Selection Accuracy
- False Positive / False Negative
- Brier Score / ECE
- Latency and token usage, only when observed from a real provider

Fake-adjudicator tests validate interfaces and evaluator behavior only. They must not be presented as model latency or token-cost measurements.

## 6. Implementation

- `evaluation.LoadJSONL`: loads and validates the JSONL dataset.
- `evaluation.Evaluate`: validates prediction completeness and computes offline metrics.\n- `evaluation.LoadBuiltinDataset`: loads the embedded, versioned synthetic fixture.
- Unit tests cover malformed data, duplicate IDs, missing predictions, out-of-range confidence, and metric calculations.
- The fixture contains 12 synthetic cases covering all six actions, duplication, updates, conflicts, scope boundaries, and multi-target relations.

## 7. Explicitly Out of Scope

- No real LLM calls.
- No model SDK, embedding, or external evaluation service.
- No automatic prompt optimization.
- No model leaderboard based on synthetic fixture scores.
- No changes to consolidation execution policy or thresholds.

The next increment should add a reproducible CLI/report and label-sliced metrics. Before integrating real providers, define a common experiment record and a redaction policy for raw responses.
