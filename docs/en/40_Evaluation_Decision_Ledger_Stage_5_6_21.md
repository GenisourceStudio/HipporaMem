# Stage 5.6.21 — Evaluation Decision Ledger & Reproducibility

## Goal

Persist every Release Decision as a non-overwritable JSON artifact and append its digest to a separate JSONL ledger. Historical decisions can be listed, inspected, and verified. Verification re-checks the decision artifact, baseline report, candidate run reports, and evaluation profile SHA-256 digests.

## Persistence Model

- `ReleaseArtifact`: stores the decision, baseline reference, candidate report paths and digests, profile path and digest, comparisons, repeated summary, and gate failures.
- `ReleaseLedgerRecord`: stores Decision ID, status, artifact path, artifact SHA-256, and recording time.
- Decision IDs are computed from the serialized decision evidence; identical evidence produces the same ID.
- Artifacts are created with `O_EXCL` and cannot be overwritten. The JSONL ledger is append-only and rejects duplicate Decision IDs.
- The Release Ledger is separate from the existing Run and Baseline registries; their schemas are unchanged.

## CLI

Release decisions are persisted automatically:

```bash
go run ./cmd/eval-registry \
  -command release \
  -registry ./artifacts/memory-evaluation.jsonl \
  -baseline-registry ./artifacts/memory-evaluation-baselines.jsonl \
  -baseline-ref retrieval-synthetic-v1 \
  -run-ids run-002,run-003,run-004 \
  -profile configs/evaluation-profiles/retrieval-synthetic-v1.json
```

Optional flags:

- `-decision-ledger`: ledger path; defaults to `artifacts/release-decisions.jsonl`.
- `-decision-artifact`: artifact path; by default the artifact is stored under `artifacts/releases/` using its Decision ID.

List history:

```bash
go run ./cmd/eval-registry -command release-history
```

Inspect and verify a decision:

```bash
go run ./cmd/eval-registry \
  -command verify-release \
  -decision-id <decision-id>
```

`inspect-release` also performs full integrity verification before returning evidence. APPROVED, REJECTED, and INCONCLUSIVE decisions are all persisted; only APPROVED exits with status zero.

## Verification Scope and Limits

Verification checks the ledger-referenced artifact digest, artifact Decision ID, profile digest, baseline report digest, and every candidate report digest. Verification fails if a source file changes or becomes unavailable.

This is local file-integrity and evidence-reference verification, not a digital signature or trusted timestamp system resistant to a malicious administrator. File paths remain dependent on the original execution environment; archived artifacts must retain access to their Artifact, Profile, and report files. No database or server-side approval service is introduced.
