# `internal/ops` — reliability and policy verification helpers

This package is verification-only. Every helper works on a caller-owned
temporary path and refuses to accept a production database path. It does not
start background services and does not mutate the running Core.

## INF-002 — Migration failure recovery (audit + drill)

Audit finding: the Core migrator in `sqlitecore/migrate.go` already applies
each schema version inside its own transaction and records the version row in
that same transaction. A crash therefore leaves a clean prefix of applied
versions; there is no partial-version state to roll forward from. `Store.Migrate`
is idempotent (versions `<= current` are skipped), and INF-001's
`BackupTo`/`VerifyBackup`/`RestoreBackup` provide the rollback point.

`SimulateInterruptedMigration` (in `migration_recovery.go`) exercises the full
paths on a temp DB: seed → verified backup → rewind to an earlier version →
replay via `sqlitecore.Open` → integrity audit → idempotent reopen → restore
backup to a separate path. `migration_recovery_test.go` covers interruption at
versions 1–4 and at head.

## INF-005 — Worker retry / crash recovery (model + tests)

Audit finding: the legacy `app.Worker` + `sqlite` job store already implement
lease claim, heartbeat renewal, capped exponential backoff, terminal failure
and worker-id fencing. The new Core path does not yet expose the same
guarantees as a reusable contract.

`lease.go` models that contract in a storage-free, clock-injected form:
exclusive acquire, generation-fenced renew/complete, expiry reclamation,
graceful `Release`/`ReleaseAll` on shutdown, retry backoff, and an
`IdempotencyLedger` for at-least-once replay safety. `lease_test.go` covers
crash expiry, stale-worker fencing, renewal, backoff, terminal exhaustion,
shutdown requeue and concurrent single-execution replay.

## INF-006 — Concurrency / long-running stress

`stress.go` runs concurrent writers (memory + matching operation in one
transaction) and readers (FTS scope search) against a fresh temp Core DB, then
audits integrity and row counts. `LockContention` reports SQLITE_BUSY events
separately from real errors. `RunStress` accepts no existing DB path; with an
empty `WorkDir` it creates and removes its own temp directory.

`cmd/core-stress` is the CLI wrapper. It has no `-db` flag at all (verified by
`main_test.go`). Long-running mode is available via `-duration`.

## INF-009 — Sensitive data policy

Audit finding: Core HTTP observability already emits only method, fixed route
label, status class and duration; `RetrievalTrace` is content-free by design.
What was missing is a single enforceable policy surface and a provider-send
boundary check.

`redaction.go` provides `ScanFields`, `RedactText`, `SafeRetrievalTrace`,
`AuditRetrievalTrace`, `SafeHTTPFields`, `AuditHTTPFields` and
`SanitizeForProvider`. `redaction_test.go` binds these to the real
`application.RetrievalTrace` and `httpapi.CoreRequestMetrics` shapes.

## INF-011 — Local data protection

See `ADR-local-data-protection.md`. **ADR written, implementation pending** for
the items listed in its status table; this package does not claim full
compliance.

## Test command

```
GOCACHE="$PWD/.gocache" go test ./internal/ops/... ./cmd/core-stress/...
```
