# Stage 5.6.11 — Annotation Review & Gold Release CLI

## Goals

Expose the annotation, adjudication, Gold Dataset construction, and provenance-verification APIs from Stages 5.6.8–5.6.10 through an offline CLI. The CLI does not call an LLM, connect to HipporaMem's primary database, or upload annotation data.

## Commands

### 1. Generate a two-annotator review

```bash
go run ./cmd/eval-consolidation \
  -annotation-review ./artifacts/annotation-review.json \
  -source-dataset ./private/source.jsonl \
  -annotations ./private/annotations.jsonl
```

- The source dataset uses the existing JSONL format.
- Annotations use JSONL, with exactly two distinct annotators per case.
- The output reports agreement and disagreement fields for each case.
- Review does not automatically resolve disagreements.

### 2. Build and publish a Gold Release

```bash
go run ./cmd/eval-consolidation \
  -gold-release ./artifacts/gold-v1 \
  -source-dataset ./private/source.jsonl \
  -annotations ./private/annotations.jsonl \
  -adjudications ./private/adjudications.json \
  -gold-version gold-v1 \
  -released-at 2026-12-11T00:00:00Z
```

Adjudications are a JSON array; use an empty array `[]` when there are no disagreements. Every disputed case requires an explicit adjudication. The release timestamp must be supplied explicitly in RFC3339 format so release metadata is reproducible.

The release directory contains:
- `dataset.json`: the final Gold Dataset.
- `manifest.json`: version, fingerprint, source dataset identity, annotation/adjudication SHA-256 digests, quality summary, and Release ID.

The CLI does not copy raw annotations or adjudications into the release directory. Maintainers should keep real annotation evidence securely on their local systems.

### 3. Verify the release and its full provenance chain

```bash
go run ./cmd/eval-consolidation \
  -verify-gold-release ./artifacts/gold-v1 \
  -source-dataset ./private/source.jsonl \
  -annotations ./private/annotations.jsonl \
  -adjudications ./private/adjudications.json
```

Verification recomputes the source dataset fingerprint and annotation/adjudication SHA-256 digests, rebuilds the Gold Dataset from the original evidence, and checks that its fingerprint matches the manifest. The lower-level `VerifyGoldRelease` checks the package itself; the CLI's full verification path requires the original evidence.

## Input constraints and security boundaries

- `-annotation-review`, `-gold-release`, and `-verify-gold-release` are mutually exclusive.
- Annotation input is JSONL; adjudication input is a JSON array.
- Exactly two independent annotators are required. Duplicate or missing annotations, unresolved disagreements, and extraneous adjudications are rejected.
- Gold Release never overwrites an existing directory; revisions require a new directory and version.
- Local read-only permissions are an accidental-modification safeguard, not a cryptographic signature or absolute immutable storage.
- CI uses synthetic fixtures to exercise the CLI. This does not imply that a real human-curated Gold Dataset exists, and CI does not access private user data.
