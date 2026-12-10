# Stage 5.6.22 — Evaluation Reproduction Engine

## Goal

Load a historical decision from the Release Decision Ledger, verify the artifact and all source evidence, then re-run the existing Compare, Repeated Evaluation, and Release Decision flow from the original baseline, candidate run reports, and evaluation profile.

The implementation reuses existing logic rather than duplicating algorithms:
- `compareRegisteredRuns`
- `summarizeRegisteredRuns`
- `releaseRegisteredRuns`
- `CompareSnapshots`, `SummarizeSnapshots`, and `DecideRelease`

## CLI

```bash
go run ./cmd/eval-registry \
  -command reproduce-release \
  -registry artifacts/memory-evaluation.jsonl \
  -baseline-registry artifacts/memory-evaluation-baselines.jsonl \
  -decision-ledger artifacts/release-decisions.jsonl \
  -decision-id <decision-id>
```

The default report path is `artifacts/reproductions/<decision-id>.json`. Override it with `-reproduction-report`. Reports are created exclusively and existing files are never overwritten.

## Status

| Status | Meaning |
| --- | --- |
| `IDENTICAL` | Replay completed and the complete original and reproduced Release Artifacts are identical. |
| `DIFFERENT` | Inputs were available and replay completed, but the decision or captured evidence differs. |
| `NOT_REPRODUCIBLE` | An artifact, profile, baseline, or run report is missing, unreadable, hash-mismatched, or cannot be replayed. |

`IDENTICAL` exits with code 0; other statuses exit non-zero. The command attempts to persist an immutable report for every status.

## Integrity and limitations

1. Resolve the artifact through the ledger and verify its SHA-256, schema, and Decision ID.
2. Verify SHA-256 for the baseline report, evaluation profile, and every candidate run report.
3. Reload the baseline and run registries and revalidate provenance.
4. Re-run comparisons, repeated evaluation, and release decision using the original Run ID order recorded in the repeated summary.
5. Compare the complete Release Artifact, not merely the APPROVED / REJECTED / INCONCLUSIVE status.

This is **offline decision replay**. It recomputes evaluation metrics and gates over stored reports; it does not invoke the original LLM, Agent, embedding model, or external service again, and therefore does not establish reproducibility of model generation. Replay requires the original registries, profile, and report files to remain accessible. Keep the working directory and path resolution consistent.

Hash checks detect accidental changes but are not digital signatures, trusted timestamps, or tamper-proof protection against an administrator who can rewrite the files. CI uses synthetic fixtures and validates the engineering path only; it does not represent real user memory or production model quality.

## Stage 5.6.23 — Reproduction Diagnostics

The Reproduction Report schema is upgraded to `release-reproduction-report-v2` and adds:

- `differences`: field-level differences containing a JSON Path, a difference kind (`ADDED` / `REMOVED` / `CHANGED`), and original/reproduced values.
- `differences_truncated`: true when more than 100 differences are found, preventing unbounded report growth.
- Stable `reason_code` values that distinguish missing/hash-invalid/unsupported artifacts, unavailable or hash-invalid baseline/profile/run evidence, registry errors, and replay execution failures.

Diffs are computed over JSON-serialized Release Artifacts, excluding the derived `decision_id`. Arrays are compared in original order; object keys are traversed lexicographically for stable output. Difference values may contain evaluation evidence; do not treat reports as sanitized public artifacts.

Common reason codes:
- `DECISION_NOT_FOUND`
- `ARTIFACT_HASH_MISMATCH`
- `ARTIFACT_SCHEMA_UNSUPPORTED`
- `BASELINE_EVIDENCE_UNAVAILABLE` / `BASELINE_HASH_MISMATCH`
- `PROFILE_EVIDENCE_UNAVAILABLE` / `PROFILE_HASH_MISMATCH`
- `RUN_EVIDENCE_UNAVAILABLE` / `RUN_HASH_MISMATCH`
- `REGISTRY_EVIDENCE_UNAVAILABLE`
- `REPLAY_EXECUTION_FAILED`

Additional reason codes:
- `ARTIFACT_UNAVAILABLE` / `ARTIFACT_INVALID`
- `PROFILE_SCHEMA_UNSUPPORTED`

`DECISION_NOT_FOUND` is reserved for a missing Release Decision in the ledger. Missing baseline or run references are classified as `REGISTRY_EVIDENCE_UNAVAILABLE`, keeping the evidence layers distinct.
