# ADR: Local Data Protection (INF-011)

- Status: **ADR written; D2/D3/D4/D5 all implemented (2026-12-18, user-authorized)**
- Date: 2026-12-17
- Scope: Core SQLite database, credential registry, backups, logs/traces, and
  the provider-send boundary for the local-first HipporaMem desktop runtime.
- Code-adjacent owner: `internal/ops/`. This ADR does **not** change the master
  implementation backlog documents.

> **Honesty note:** this document records the threat model and the decisions.
> It does **not** by itself close INF-011. Several decisions below are already
> enforced in code; the remaining ones are explicitly listed as pending. INF-011
> must not be reported as "fully implemented" on the strength of this ADR alone.

## Context

HipporaMem is local-first: memory content, retrieval traces and credentials
live on the user's machine rather than in a managed service. That reduces
network exposure but moves the confidentiality burden to filesystem permissions,
process boundaries and observability discipline. The Core refactor introduced
`sqlitecore` (WAL SQLite), `BackupTo`/`VerifyBackup`/`RestoreBackup`, an HTTP
credential registry, content-free `RetrievalTrace`, and structured HTTP
metrics. A documented threat model is required before these pieces can be
treated as a coherent protection policy.

## Threat model

| Asset | Adversary / vector | Current mitigation | Gap / decision |
|---|---|---|---|
| Core SQLite DB (`core.db`, `-wal`, `-shm`) | Another local user or process reading memory content | `sqlitecore.Open` creates parent dirs `0700` and chmods the DB to `0600`; WAL mode keeps sidecars next to the DB | At-rest encryption is **not** implemented (D1) |
| Backups (`VACUUM INTO` snapshots) | Copy-out, stale WAL, permission inheritance | `BackupTo` refuses overwrite, chmods `0600`; `RestoreBackup` verifies, chmods `0600`, removes stale `-wal`/`-shm` | Backup encryption/off-site policy is **pending** (D2) |
| Credential registry (`agents.json` etc.) | World-readable tokens, symlink/swap attacks | `file_authorizer` rejects registries with group/other bits; writes use `0600` temp files | OS keychain integration is **pending** (D3) |
| Logs, metrics, `RetrievalTrace` | Query text, memory IDs, tokens or local paths leaking to disk/console | `RetrievalTrace` is content-free by construction; HTTP metrics use fixed route labels; `ops.ScanFields` / `SafeRetrievalTrace` / `SafeHTTPFields` enforce an allow-list in tests | Runtime wiring of the scanner into the logger is **pending** (D4) |
| Provider payloads | Private query text or credentials sent to a model provider | `ops.SanitizeForProvider` drops forbidden keys and redacts residual strings | Runtime enforcement at every provider call site is **pending** (D5) |
| Multi-agent / MCP local access | One agent reading another agent's private scope | Scope model (`personal`, `project`, `agent_private`) and authorization boundaries exist in Core HTTP/MCP layers | Audit coverage is continuous; treat as **in scope, not closed by this ADR** (D6) |
| Process memory / crash dumps | Secrets or memory content in core dumps | Out of scope for v1 (desktop OS controls) | Document as accepted risk (D7) |

## Decisions

### D1 — Filesystem permissions, not application encryption, for the v1 DB at rest

Rely on `0700` directories and `0600` database files. Encryption at rest is
deferred because key management on a local desktop would either move the
problem to a keyring (see D3) or require a passphrase the user must manage.
The `ops` recovery/stress helpers never open a caller-supplied production DB;
their fixtures are created under `t.TempDir()` / `os.MkdirTemp`.

### D2 — Backups are verified, offline and local-only

`BackupTo` uses `VACUUM INTO` under WAL, refuses to overwrite, and sets `0600`.
`VerifyBackup` checks `integrity_check`, schema version and row counts.
`RestoreBackup` is an offline operation that removes stale `-wal`/`-shm` files.
No network upload or cloud sync is part of the backup path. **Implemented 2026-12-18 (user-authorized)**: `sqlitecore.EncryptBackupFile`/`DecryptBackupFile` (AES-256-GCM, `HPB1` container, `HIPPORA_BACKUP_KEY` 32-byte hex/base64, key-id check before decrypt) + `BackupRetention(dir,prefix,keep)`; `cmd/core-backup -encrypt` and encrypted-aware verify/restore.

### D3 — Credentials stay in `0600` files until a keyring port exists

The credential registry already rejects group/other-readable files and uses
secure temp files. **Implemented 2026-12-18 (user-authorized)**: new `internal/keyring` port with `MacOSKeychain` (uses `/usr/bin/security` generic-password items) and a `FileStore` 0600 fallback; `httpapi.LoadKeyringAuthorizer(ctx, kr, account)` loads the same registry JSON from the keyring. The `0600` file registry remains supported.

### D4 — Observability uses allow-lists

Structured HTTP logging records only method, fixed route label, status class
and duration. `RetrievalTrace` records counts, fixed route names, a short query
hash and IDs, never query text or memory content. `ops.SafeRetrievalTrace` goes
further and hashes identifiers; `ops.ScanFields` and `ops.AuditHTTPFields` are
the enforceable policy checks used in tests. Raw paths and query/body/header
fields are rejected.

### D5 — Provider-send boundary is deny-and-redact

`ops.SanitizeForProvider` recursively drops forbidden keys (`query`, `body`,
`content`, `authorization`, `api_key`, `token`, `secret`, ...) and redacts
token/path/URL-query patterns in residual strings. The helper is verified by
unit tests; calling it at every provider boundary is still required before this
decision is considered implemented.

### D6 — Authorization boundaries remain the primary multi-agent control

Scope checks at HTTP and MCP entry points, not file encryption, are the
intended defense between agents. This ADR does not restate those contracts.

### D7 — Accepted risk: process memory and crash dumps

v1 does not zeroize memory or suppress core dumps. This is accepted and should
be revisited if the product targets regulated environments.

## Verification evidence

- `internal/ops/redaction.go` + `redaction_test.go`: policy scanner, redactor,
  `RetrievalTrace` and HTTP observability bindings, provider-boundary tests.
- `internal/ops/migration_recovery.go` + tests: backup/restore drill on temp DB.
- `internal/ops/stress.go` + `cmd/core-stress`: temp-DB concurrency drill.
- Existing `sqlitecore` tests assert `0600` DB/backup permissions.

## Status of implementation

| Decision | Code state |
|---|---|
| D1, D2 | File permissions + verified backup/restore in `sqlitecore`; **D2 encryption/retention implemented** (`backup_crypto.go`) |
| D3 | **keyring port implemented** (`internal/keyring` + `httpapi.LoadKeyringAuthorizer`); `0600` file registry remains fallback |
| D4 | Content-free traces implemented; runtime HTTP logger now emits allow-listed fields only (`internal/httpapi/core_observability.go`) |
| D5 | `ops.RedactText` wired into `llmcore.MemoryExtractor` provider payload (content/actor/metadata) |
| D6 | Authorization implemented elsewhere; out of scope here |
| D7 | Accepted risk |

**Conclusion (2026-12-18, user-authorized):** all four decision areas landed:
D2 encrypted backups + retention (`sqlitecore/backup_crypto.go`), D3 keyring
(`internal/keyring`, `httpapi.LoadKeyringAuthorizer`), D4 log allow-list, D5
provider-boundary redaction. INF-011 can be considered implemented for the
designed scope; D1 file-permission model and D7 accepted risk unchanged.
