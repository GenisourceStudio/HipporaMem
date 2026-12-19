# Stage 5.6.5 — Consolidation Benchmark Runner & Experiment Registry

**Status:** Initial implementation  
**Scope:** Reproducible offline evaluation orchestration. It does not call a real LLM or access the HipporaMem database.

## 1. Goal

Organize datasets, predictions, experiment metadata, and evaluation reports into a repeatable benchmark workflow, with a traceable registry entry for every run.

## 2. Manifest

The manifest is JSON:

```json
{
  "version": "v1",
  "runs": [
    {
      "id": "model-a-prompt-v1",
      "dataset_path": "../datasets/consolidation-v1.jsonl",
      "predictions_path": "../predictions/model-a.jsonl",
      "model_provider": "openai-compatible",
      "model_version": "model-snapshot",
      "prompt_version": "prompt-v1",
      "schema_version": "decision-v1",
      "calibration_bins": 10
    },
    {
      "id": "model-b-prompt-v1",
      "dataset_path": "../datasets/consolidation-v1.jsonl",
      "predictions_path": "../predictions/model-b.jsonl",
      "model_provider": "openai-compatible",
      "model_version": "another-model-snapshot",
      "prompt_version": "prompt-v1",
      "schema_version": "decision-v1",
      "calibration_bins": 10
    }
  ]
}
```

- `version` and a unique, filename-safe run `id` are required.
- `predictions_path` is required. If `dataset_path` is omitted, the embedded v1 dataset is used.
- Relative input paths are resolved against the manifest directory.
- `calibration_bins` defaults to 10.
- Each run independently validates its dataset and predictions before evaluation.

## 3. Run a Benchmark

```bash
go run ./cmd/eval-consolidation \
  -manifest ./benchmarks/consolidation-v1.json \
  -out-dir ./artifacts/consolidation \
  -registry ./artifacts/experiments.jsonl
```

Each run produces:
- `<run-id>.json`: machine-readable full evaluation report.
- `<run-id>.md`: human-readable Markdown report.

Reports are written to temporary files and atomically renamed to avoid partial output files.

## 4. Experiment Registry

The registry is append-only JSONL. Each record contains:
- Run ID and UTC recording time.
- Dataset Version and Dataset Fingerprint.
- SHA-256 digests of dataset, prediction, and report contents.
- JSON / Markdown report paths.
- Model Provider / Version, Prompt Version, and Schema Version.
- Overall metrics.

Content digests track changes to experiment inputs and artifacts. Dataset Fingerprint identifies the parsed case set. The raw dataset file SHA-256 and normalized Dataset Fingerprint are intentionally different concepts.

## 5. Current Limitations

- Runs execute sequentially; there is no concurrent scheduler.
- The registry is a local JSONL file. It does not provide query services, lock coordination, or multi-process concurrent-write guarantees.
- The runner does not generate predictions by calling a model. Predictions must be supplied by an external workflow.
- Reusing a run ID overwrites its report files and appends another registry record. Use unique IDs for each experiment.
- If a later manifest run fails, earlier reports and registry entries remain. There is no global transaction or rollback across runs.
- This stage does not rank models or claim statistical significance. Interpret results with report comparisons and repeated-run statistics over matching Dataset Fingerprints.

## 6. CI

CI runs the Manifest Runner against repository synthetic predictions and verifies that JSON reports, Markdown reports, and the registry are generated. This fixture validates the execution path only; it is not evidence of real model quality.
