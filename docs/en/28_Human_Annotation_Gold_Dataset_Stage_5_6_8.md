# Stage 5.6.8 — Human Annotation & Gold Dataset Curation

## Goal

Provide an offline workflow from independent double annotation through adjudication to a frozen Gold Dataset. This workflow does not call a model or connect to the primary SQLite database.

## Data Structures

- `Annotation`: Case ID, Annotator ID, Action, Target IDs, Survivor ID, Labels, Notes, and UTC annotation time.
- `Adjudication`: Case ID, adjudicator, final Case, rationale, and decision time.
- `AnnotationReview`: agreement status and fields in disagreement for each case.

## Workflow

1. Prepare an annotation case pack without answer-revealing hints.
2. Collect exactly two independent annotations per case from distinct annotators.
3. Use `ReviewAnnotations` to detect disagreement in Action, Targets, Survivor, and Labels.
4. Unanimous cases may enter the Gold candidate directly; every disputed case requires an explicit adjudication.
5. `BuildGoldDataset` rejects unresolved disputes, unnecessary adjudications, unknown cases, and invalid final labels.
6. Validate the resulting dataset, record its version and fingerprint, then freeze it through a maintainer-controlled release.

## Quality Rules

- Annotators must not see each other's submissions before completion.
- An annotator must not be the sole adjudicator of their own case.
- Rationale must state supporting evidence, not merely "agree" or "disagree".
- Never overwrite a released version; publish a new version and run Dataset Diff.
- Synthetic fixtures and human-curated gold datasets must remain separately identified and reported.
- Case packs and annotation records containing real memories stay local by default and must not be committed.

## Scope

This implementation provides double-annotation integrity checks, disagreement detection, and Gold Dataset construction APIs. It does not include a web annotation UI, identity management, cryptographic signatures, or remote collaboration storage. Pairwise agreement is not a statistical inter-annotator reliability coefficient; Cohen's Kappa or similar analysis should be added once sample sizes justify it.
