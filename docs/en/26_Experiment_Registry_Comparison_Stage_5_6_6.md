# Stage 5.6.6 — Experiment Registry Lookup & Comparison

**Status:** Initial implementation

## 1. Goal

Add lookup and comparison workflows to the local Experiment Registry introduced in Stage 5.6.5. Run IDs identify baseline and candidate experiments; their reports are loaded and integrity-checked before comparison.

## 2. CLI

Compare two registered experiments:

```bash
go run ./cmd/eval-consolidation \
  -registry ./artifacts/experiments.jsonl \
  -compare-runs model-a-prompt-v1,model-b-prompt-v1 \
  -comparison ./artifacts/comparison.json
```

The argument order is `baseline,candidate`. If `-comparison` is omitted, output is written to stdout.

## 3. Registry API

- `LoadExperimentRegistry`: read and validate the JSONL registry.
- `FindExperimentRun`: locate an exact Run ID.
- `CompareRegisteredRuns`: load both reports and call the existing `CompareReports`.
- Multiple entries with the same Run ID are considered ambiguous and cause an error; the latest entry is not silently selected.
- Report SHA-256, Dataset Version, and Dataset Fingerprint must match registry metadata or comparison is rejected.

## 4. Dataset Compatibility

Comparison still requires compatible Dataset Version, Dataset Fingerprint, Calibration Bins, and sample counts. Different model or Prompt versions are the reason to compare; different datasets or evaluation parameters are not directly comparable.

## 5. Security and Limitations

- The registry and reports are local files.
- SHA-256 detects accidental artifact changes; it is not a digital signature and does not protect against malicious modification by a party with write access.
- Reports are read from paths stored in the registry. If the registry or report directory is moved, paths must be updated accordingly.
- Reusing a Run ID creates lookup ambiguity; use a fresh ID for every experiment.
- This workflow compares existing offline predictions only. It does not invoke models, write to the database, or execute Consolidation Plans.

## 6. CI

CI creates two synthetic fixture experiments with distinct Run IDs, compares them through the registry, and verifies the comparison JSON artifact. This validates the end-to-end workflow only; it is not evidence of model quality.
