# Stage 5.6.9 — Annotation Reliability & Gold Dataset Release

## Goals

Add reproducible annotation quality analysis and a Gold Dataset release manifest on top of the two-annotator workflow from Stage 5.6.8. The implementation remains offline: it does not call an LLM or connect to HipporaMem's primary database.

## Annotation reliability

`AnalyzeAnnotationReliability` reports:
- Case and annotator counts, raw action agreement, and Cohen's Kappa.
- Exact target-set agreement and mean Jaccard similarity.
- Applicable survivor sample count and exact agreement.
- Exact label agreement.
- Per-field disagreement counts.

Cohen's Kappa is applied only to Expected Action, a nominal classification field. If expected chance agreement is one and the denominator is zero, the API returns nil with an explicit reason. Perfect agreement on a single category is reported as Kappa=1. Targets, survivors, and labels use field-level agreement statistics rather than being misrepresented as Kappa.

## Gold release

`BuildGoldRelease` packages the dataset produced by independent annotations and required adjudications with a manifest containing:
- Dataset kind (fixed to `human_curated`), version, fingerprint, and case count.
- Source dataset version and fingerprint.
- Annotation and adjudication SHA-256 digests.
- Schema version, UTC release timestamp, and quality summary.
- A deterministic Release ID derived from content identity fields.

`VerifyGoldRelease` validates the released dataset version, fingerprint, and case count against the manifest. `WriteGoldRelease` writes `dataset.json` and `manifest.json` to a local release directory using read-only file permissions.

## Dataset-kind boundary

- Built-in and automatically generated test fixtures are synthetic.
- A human-curated release requires independent human annotations and adjudication where needed.
- Evaluation results for these two dataset kinds must be interpreted separately; synthetic scores are not evidence of performance on a human-curated benchmark.
- No real human annotation data is added to this repository by this stage; tests use synthetic fixtures only.

## Limitations

There is no web annotation UI, identity authentication, digital signature, remote collaboration, or remote release service. Local read-only file permissions are an accidental-modification safeguard, not cryptographic immutability. Revisions should create a new version and Release ID rather than overwrite an existing release.
## Stage 5.6.10 — Release Provenance Verification & No-Overwrite Protection

Beyond the manifest checks from Stage 5.6.9, the release API now provides stronger verification:

- `VerifyGoldReleaseEvidence` accepts the original source dataset, annotation set, and adjudication set.
- It recomputes the source dataset fingerprint and annotation/adjudication SHA-256 digests.
- It rebuilds the Gold Dataset from the supplied evidence and checks its fingerprint against the release manifest.
- Calling `VerifyGoldRelease` alone checks consistency between the packaged dataset and manifest. Verifying the actual provenance chain requires the original evidence sets.

`WriteGoldRelease` now requires the destination release directory not to exist and refuses to overwrite an existing release. If writing fails, the newly created directory is cleaned up. Files use read-only permissions; this is an accidental-modification safeguard, not a cryptographic signature or absolute OS-level immutable-storage guarantee.

Tests cover valid provenance evidence, missing adjudication evidence, dataset tampering, and rejection of a second write to the same release directory.
