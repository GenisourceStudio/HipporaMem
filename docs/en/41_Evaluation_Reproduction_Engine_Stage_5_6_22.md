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


## Stage 5.6.24 — Reproduction History & Query

After `reproduce-release` writes an immutable Reproduction Report, it appends a JSONL history record. This registry is separate from the Release Decision Ledger: one records replay attempts; the other records release decisions.

### CLI

```bash
go run ./cmd/eval-registry -command reproduction-history -reproduction-registry artifacts/reproduction-history.jsonl -decision-id <decision-id> -reproduction-status IDENTICAL
go run ./cmd/eval-registry -command inspect-reproduction -reproduction-registry artifacts/reproduction-history.jsonl -reproduction-id <reproduction-id>
go run ./cmd/eval-registry -command verify-reproduction -reproduction-registry artifacts/reproduction-history.jsonl -reproduction-id <reproduction-id>
```

### Registry record

Each record contains `reproduction_id`, `original_decision_id`, `status`, `reason_code`, `report_path`, `report_sha256`, and `recorded_at`. The reproduction ID is derived from the report SHA-256 and the record timestamp. Identical reports from separate replay attempts can therefore be recorded independently. The report's exact-byte digest is stored separately as `report_sha256`, without adding a self-referential field to the report.

The registry is append-only. Queries support Decision ID and Status filters. Verification recomputes the report digest and checks its schema, Decision ID, status, and reason code against the registry entry.

### Integrity boundaries

This is an append-only JSONL record intended for a local single-writer workflow. Duplicate detection uses load-then-append and does not provide cross-process transactional concurrency. SHA-256 detects report changes; it is not a digital signature or protection against a malicious administrator. Report paths depend on the filesystem layout at invocation time. Moving reports requires a deliberate archive/path-management strategy; the registry is not a self-contained archive.


## Stage 5.6.25 — Reproduction History Integrity Audit

A read-only full audit command is now available:

```bash
go run ./cmd/eval-registry \
  -command verify-reproduction-history \
  -reproduction-registry artifacts/reproduction-history.jsonl
```

The command first validates JSONL registry structure, schema, and duplicate IDs. It then verifies every referenced Reproduction Report: readability, SHA-256, supported report schema, and consistency of Decision ID, Status, and Reason Code with the registry record.

The output includes `total`, `verified`, `failed`, and per-record `failures`. A malformed registry causes a direct command error. If the registry is readable but one or more reports fail integrity checks, the command still emits the audit summary and exits non-zero. The audit does not modify the registry or reports.

Use this command in CI, before archiving, or for periodic integrity checks. It validates reports referenced by the current registry; it does not establish whether an authorized operator previously rewrote the registry. SHA-256 is not a signature or protection against malicious tampering. CI uses synthetic fixtures.


## Stage 5.6.26 — Reproduction Archive & Lifecycle

A portable archive directory and JSONL manifest are now available. The archive command first verifies the source History Registry and every source report, copies each report into the archive directory using the stable filename `reproduction_id.json`, and appends a manifest entry containing the original Decision ID, status, reason code, relative report filename, SHA-256, and RecordedAt.

```bash
go run ./cmd/eval-registry \
  -command archive-reproduction-history \
  -reproduction-registry artifacts/reproduction-history.jsonl \
  -reproduction-archive artifacts/reproduction-archive
go run ./cmd/eval-registry \
  -command verify-reproduction-archive \
  -reproduction-archive artifacts/reproduction-archive
```

Archiving copies; it never moves or deletes source reports and never rewrites the original History Registry. Repeated execution is idempotent: matching IDs and digests are counted as already archived; conflicting digests or destination contents fail. Archive report files use exclusive creation, and the manifest is append-only. Verification checks manifest structure, duplicate IDs, report readability, SHA-256, schema, and identity fields, returning a non-zero exit code when evidence is damaged.

The manifest uses filenames relative to the archive directory, so the directory can be copied as one archive unit. Automatic source deletion, retention policies, cross-process locking, and remote object storage are not included. Back up the archive directory independently. SHA-256 provides integrity checking, not signatures or protection against malicious tampering. CI uses synthetic fixtures.


## Stage 5.6.27 — Archive Snapshot Provenance

Archiving now also creates an immutable snapshot file:

`snapshots/<source-registry-sha256>.json`

The snapshot records:
- Archive ID, derived from the SHA-256 of the source Registry's exact bytes at archive time
- Creation time, source Registry path, and source Registry digest
- The Reproduction IDs included in this snapshot
- Each entry's relative archive filename, report digest, and identity fields

Re-archiving the same Registry byte snapshot reuses the existing snapshot. Conflicting content under the same Archive ID is rejected rather than overwritten. Appending records to the source Registry creates a new snapshot ID and does not invalidate earlier snapshots. Archive verification checks the snapshot schema, ID/filename relationship, record-list consistency, and whether referenced reports remain present in the archive manifest.

The snapshot preserves the source Registry digest and record list captured at archive time. Verification does not require the original Registry file to remain available, so it does not prove that the current source Registry is unchanged. SHA-256 is not a signature or trusted timestamp.



## Stage 5.6.28 — Archive Restore & Portability Verification

Archive inspection and safe report restoration are now available:

```bash
# Inspect records, integrity results, and Registry snapshot summaries
go run ./cmd/eval-registry \
  -command inspect-reproduction-archive \
  -reproduction-archive artifacts/reproduction-archive

# Restore every report in the archive
go run ./cmd/eval-registry \
  -command restore-reproduction-history \
  -reproduction-archive artifacts/reproduction-archive \
  -restore-dir artifacts/restored-reproductions

# Restore selected records (comma-separated IDs)
go run ./cmd/eval-registry \
  -command restore-reproduction-history \
  -reproduction-archive artifacts/reproduction-archive \
  -restore-dir artifacts/restored-selected \
  -reproduction-ids <reproduction-id>
```

Restore performs full archive verification first and refuses to proceed if any archived report fails verification. The destination directory must not already exist, preventing accidental overwrites. Reports are written into a temporary staging directory beside the destination; the completed directory is published with a directory rename only after all files have been written. Failed restores clean up the staging directory. Omitting `-reproduction-ids` restores every report; specifying IDs restores only those records and rejects unknown or duplicate IDs.

Manifest report filenames must exactly match `<64-character-hex-reproduction_id>.json`, preventing untrusted manifest values from being interpreted as arbitrary paths. Restore outputs report files only. It does not reconstruct the original Reproduction History Registry or restore the original Source Registry bytes.

CI validates portability by moving the entire archive directory and then inspecting and restoring it from the new location. Manifest and snapshot paths are archive-relative; the snapshot's `source_registry_path` is provenance metadata, not a dependency for restore. Since the snapshot does not contain the original Registry bytes, restore is not an exact reconstruction of that Registry.

This implementation targets a local single-machine filesystem. The staging directory is created under the destination's parent so publication can use a same-filesystem directory rename. Cross-filesystem atomic copy, cross-process locking, and remote object storage are not provided.

## Stage 5.6.29 — Restore Provenance Manifest & Verification

Each restore now writes a `restore-manifest.json` into the destination directory. It records:
- Restore manifest schema version and UTC creation time;
- SHA-256 of the source archive manifest;
- Each restored Reproduction ID, filename, and restored file SHA-256.

The restored output can be verified without access to the source archive:

```bash
go run ./cmd/eval-registry \
  -command verify-restored-reproduction-history \
  -restore-dir artifacts/restored-reproductions
```

The verifier checks the manifest schema, source digest format, duplicate IDs, constrained filenames, report existence, and SHA-256 values. It returns total / verified / failed / failures. CI covers post-restore verification and detection of a tampered restored report.

The restore manifest is an auditable integrity inventory, not a digital signature. The source archive manifest digest identifies the bytes observed at restore time. SHA-256 alone does not provide authenticity or tamper resistance if an attacker can modify both restored reports and the restore manifest.

## Stage 5.6.30 — Restore Identity & Provenance Verification

The restore manifest now carries the original Decision ID, Status, Reason Code, and RecordedAt for each restored report, in addition to its filename and SHA-256.

The `verify-restored-reproduction-history` command now:
1. Verifies each restored file's SHA-256.
2. Parses the Reproduction Report and checks its schema, Decision ID, Status, and Reason Code against the restore manifest.
3. Parses the original RecordedAt and recomputes the Reproduction ID using the History Registry rule (report digest + UTC RFC3339Nano timestamp).
4. Rejects altered identity metadata, invalid timestamps or statuses, and IDs inconsistent with the recorded provenance.

The restored directory is therefore more than a collection of hash-checked JSON files: it contains enough metadata to independently re-validate Reproduction History identity relationships. Tests cover detection of a modified Status in the restore manifest.

Boundary: this verifies consistency between reports and the restore manifest, not who originally issued the manifest. An attacker able to rewrite both a report and its manifest can recompute hashes; without a digital signature or external trust anchor, authenticity is not guaranteed.

## Stage 5.6.31 — Restore Directory Strict Integrity

Restore verification now validates the directory structure in addition to files referenced by the manifest:
- `restore-manifest.json` must be a regular file; symlinks are rejected.
- Every restored report must be a regular file; symlinks and other non-regular entries are rejected.
- Unlisted directory entries are rejected so unverified reports or unrelated content cannot silently coexist with the restore set.
- Every manifest record must still pass SHA-256, report identity, and Reproduction ID verification.

Tests cover untracked files and symlinked reports. This keeps the directory's content set strictly aligned with its restore manifest.

## Stage 5.6.32 — Archive Directory Strict Integrity

Archive verification now validates the complete directory layout before reading trusted content:

- The archive root must be a real directory and the manifest must be a regular file.
- The snapshots path must be a real directory, not a symlink.
- The root permits only the manifest, the snapshots directory, and report files named by valid Reproduction IDs.
- The snapshots directory permits only regular JSON files named by valid Archive IDs.
- Untracked entries, directories, symlinks, and other non-regular files are rejected.
- Structural checks run before archive content is read, preventing symlink traversal to external files.

This provides directory-structure and file-type integrity checks, not digital signatures or source authenticity.


## Stage 5.6.33 — Archive Manifest-to-Directory Exact Set Integrity

Archive verification now requires an exact match between the manifest and the report files in the archive root:

- Every manifest record must have its corresponding `<reproduction_id>.json` file.
- A root-level report whose filename is a valid 64-character Reproduction ID is still rejected when it has no manifest record.
- A missing report referenced by the manifest makes the archive structurally invalid before report contents are read.
- This complements Stage 5.6.32 file-type and symlink checks: valid naming alone no longer makes an unregistered file part of the archive.

Tests cover both a valid-looking but unregistered report and a report missing from the archive directory. This remains local archive structure and integrity validation; it does not provide digital signatures or source authenticity.


## Stage 5.6.34 — Archive Snapshot Provenance Integrity

Archive snapshot verification now validates the complete provenance record:

- At least one snapshot must exist; an empty snapshots directory is rejected.
- Archive IDs must be valid 64-character hexadecimal values and match both the filename and Source Registry SHA-256.
- CreatedAt must be non-zero, Source Registry Path must be non-empty, and the snapshot record list must be non-empty with matching lengths.
- Every snapshot record must exactly match all fields of its corresponding current Archive Manifest record, rather than comparing only the report filename and digest.
- Duplicate Reproduction IDs, IDs absent from the manifest, and altered identity metadata are rejected.

Tests cover a tampered snapshot Decision ID and a missing snapshot file. These checks establish internal consistency with the current archive evidence; they do not provide signatures, trusted timestamps, or authentication of the source actor.


## Stage 5.6.35 — Archive Reproduction Identity Derivation

Archive verification now recomputes each Reproduction ID from the Manifest report digest and RecordedAt:

`SHA256(report_sha256 + "\n" + UTC(RecordedAt).RFC3339Nano)`

- RecordedAt must be a valid RFC3339Nano timestamp.
- The recomputed ID must exactly match the Reproduction ID in the Manifest.
- This check runs after report digest and report identity validation; failures are included in the per-record verification result.
- A regression test tampers with RecordedAt in both the Manifest and Snapshot, keeping those fields mutually consistent but leaving the derived Reproduction ID unchanged; verification must reject the archive.

This closes the archive-level identity derivation gap and aligns it with restore verification. It remains an internal consistency check and does not provide digital signatures, trusted timestamps, or source-actor authentication.


## Stage 5.6.36 — Restore Root and Manifest Structural Integrity

Restore verification now validates the output root before reading the manifest and enforces stronger manifest structure:

- The output path must be non-empty and refer to a real directory; symlink roots are rejected.
- The restore manifest must have a non-zero CreatedAt value.
- The restore manifest must contain at least one record; empty record sets are rejected.
- Regression tests cover an empty path, symlinked root, empty Records, and zero CreatedAt.

These checks prevent directory aliases or structurally empty manifests from being treated as valid restores. They remain structural and consistency checks, not digital signatures or proof of authenticity.


## Stage 5.6.37 — Archive Manifest Record Schema Integrity

Archive manifest loading now rejects records with invalid structure or fields:

- Report SHA-256 must be a valid 64-character hexadecimal digest.
- OriginalDecisionID must be non-empty.
- Status must be one of the three supported Reproduction states.
- RecordedAt must be a valid RFC3339Nano timestamp.
- Existing SchemaVersion, ReproductionID, ReportFile, and duplicate-ID checks remain enforced.

Regression tests cover malformed digests, empty decision IDs, unknown statuses, and invalid timestamps. These checks run before archived report reads and snapshot alignment, preventing invalid manifest records from entering subsequent verification.


## Stage 5.6.38 — Archive Snapshot Coverage Integrity

Archive verification now requires every Reproduction record in the manifest to be covered by at least one registry snapshot.

- Track the Reproduction IDs covered while validating snapshots.
- After all snapshots are validated, ensure every manifest record has coverage.
- Any uncovered manifest record causes archive verification to fail.
- Multiple snapshots may contain the same record; coverage is required at least once, not in every snapshot.

A regression test creates an archive with two Reproduction records, tampers with its snapshot by removing one record and its corresponding ID, and verifies that the missing coverage is detected.

This check guarantees complete reference coverage between the archive manifest and snapshot set. It does not cryptographically authenticate the original registry file contents.


## Stage 5.6.39 — Archive Manifest Reason Code Integrity

Archive Manifest records now require a non-empty `reason_code` in addition to the existing schema, identity, digest, status, and timestamp checks.

- Whitespace-only reason codes are rejected while loading the manifest, before report verification or snapshot alignment.
- A regression case mutates a valid record's reason code to whitespace and confirms archive verification rejects the malformed manifest.
- The rule preserves the report-to-manifest identity check: a valid reason code must still match the archived Reproduction Report.

This is schema and internal-consistency validation. It does not authenticate who created or modified the archive.


## Stage 5.6.40 — Archive JSON Strict Parsing Integrity

Archive Manifest and Registry Snapshot files now use strict JSON parsing:

- Duplicate keys within a JSON object are rejected instead of relying on decoder overwrite behavior.
- Fields not declared by the corresponding Go schema are rejected.
- Additional JSON values after the single expected document are rejected.
- Strict parsing applies to each Manifest JSONL record and to Snapshot objects, including their nested Manifest Records.
- Regression tests cover duplicate keys and unknown fields in both Manifest and Snapshot inputs, as well as trailing JSON values.

This tightens archive input parsing without changing the Archive schema version or lifecycle. These parsing and consistency checks do not provide digital signatures, source-actor authentication, or protection against a malicious administrator.


## Stage 5.6.41 — Archive Reproduction Report Strict Parsing

Archive verification now parses each archived Reproduction Report using the same strict JSON rules as its Manifest and Registry Snapshots:

- Duplicate object keys are rejected.
- Unknown fields are rejected.
- Additional JSON values after the report document are rejected.
- Report schema and identity consistency checks continue after strict decoding.

Regression tests cover duplicate keys, unknown fields, and trailing JSON values in Reproduction Report payloads. This prevents ambiguous report interpretation during archive verification without changing the report or archive schema versions.

These checks provide parsing and internal-consistency guarantees only; they do not provide digital signatures, source-actor authentication, or protection against a malicious administrator.


## Stage 5.6.42 — Restore Evidence Strict Parsing

Restore verification now applies strict JSON parsing to the Restore Manifest and every restored Reproduction Report. Archive inspection also uses strict parsing for Registry Snapshots, matching the archive verifier.

- Duplicate object keys, unknown fields, and trailing JSON values are rejected in the Restore Manifest.
- Restored Reproduction Reports reject duplicate keys, unknown fields, and trailing JSON values after their SHA-256 is verified.
- Snapshot inspection no longer uses a permissive JSON decoder.
- Regression tests cover ambiguous Restore Manifest inputs and a restored Report whose digest is updated to match its ambiguous bytes, ensuring parsing—not merely hash mismatch—rejects it.

No Restore Manifest, Report, or Archive schema version changes. These checks establish strict parsing and internal consistency, not signatures or authenticity.

## Stage 5.6.43 — Restore Manifest Record Schema Integrity

Restore verification now rejects Restore Manifest records with an empty or whitespace-only Reason Code. This aligns restored evidence validation with the Archive Manifest schema rule and prevents an incomplete record from being accepted merely because the report contains the same empty value.

A regression test restores a valid archive, changes the Restore Manifest Reason Code to whitespace, and confirms that verification marks the record as failed.

This is schema and internal-consistency validation only. It does not provide signatures, source-actor authentication, or protection against an administrator who can rewrite both reports and manifests.

## Stage 5.6.44 — Restore Manifest Reason Code Boundary Coverage

Extend Restore Manifest Reason Code regression coverage to reject both an empty string and values containing only whitespace characters (spaces, tabs, and newlines). Each case starts from a valid Archive → Restore flow and then mutates the Restore Manifest, ensuring the test exercises Restore schema validation rather than an invalid fixture.

This stage adds explicit boundary coverage for the rule implemented in Stage 5.6.43. It does not change runtime behavior, the Manifest Schema Version, or the restore lifecycle.
