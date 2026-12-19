# Core MCP Runtime Cutover and Legacy Compatibility Policy — Stage 6.3.20

## Goal

Define the responsibilities, configuration, tool contracts, and data boundaries of the old and new MCP runtimes. Provide a concrete migration path while retaining the old entry point until client migration has been accepted.

This stage establishes the **canonical MCP entry point and a deprecation compatibility policy**. It does not remove the legacy runtime or silently proxy legacy tools to the new Core.

## Runtime Inventory and Target State

| Entry point | Current responsibility | Configuration / storage | Stage status |
|---|---|---|---|
| `cmd/hippora-core-mcp` | Canonical MCP entry point for the new Core Application API; exposes seven Scope-authorized Memory tools | `core_server.*`, `HIPPORA_AGENT_TOKEN`, separate Core SQLite and Credential Registry | Canonical path; continue maintaining it |
| `cmd/hippora-mcp` | Legacy `internal/app` runtime, including event ingestion, LLM extraction, Embedding / Vector, Worker, optional summary triggers, and legacy Memory tools | `storage.*`, `gateway.*`, `embedding.*`, `summary.*`; legacy SQLite schema | Deprecated; retained during a compatibility window, with no automatic redirect |

The legacy command now emits a deprecation warning to **stderr** at startup. The warning identifies the new entry point, database isolation, tool-contract differences, and lack of automatic migration. It never writes the warning to MCP JSON-RPC stdout, which must remain protocol-only.

## Tool and Capability Compatibility Boundary

The new Core MCP exposes seven tools:

- `hippora_core_recall`
- `hippora_core_create_memory`
- `hippora_core_get_memory`
- `hippora_core_update_memory`
- `hippora_core_archive_memory`
- `hippora_core_restore_memory`
- `hippora_core_delete_memory`

The Scope in tool arguments must be within the read/write grants of the Agent's Credential Registry entry. The new entry point does not trust an arbitrary Agent identity supplied by a request.

Legacy MCP tools are built on the old `internal/app` domain model and ingestion pipeline. In particular, the LLM Extraction, asynchronous Worker, and summary queue behind legacy `hippora_ingest_event` are not equivalent to Core Memory CRUD / Recall. Therefore:

1. Legacy tool names and parameters cannot be migrated by renaming alone.
2. Core MCP does not implicitly replace legacy event ingestion, LLM extraction, or the legacy Worker. Clients requiring those capabilities must retain that path or integrate a separate Agent Runtime.
3. The two runtimes do not dual-write or proxy requests to each other at startup.
4. Client migration must revalidate tool semantics, Scope permissions, and idempotency-key behavior.

## Configuration and Data Isolation

The legacy runtime uses `storage.db_path`. The new Core MCP uses `core_server.db_path` and `core_server.credential_registry`, and requires `HIPPORA_AGENT_TOKEN`. The two runtimes must not point to the same SQLite file.

Recommended Core MCP configuration:

~~~yaml
core_server:
  enabled: true
  addr: "127.0.0.1:8788"
  db_path: "~/.hippora/core.db"
  credential_registry: "~/.hippora/agents.json"
~~~

`core_server.enabled` must be explicitly set to `true`. The Credential Registry is loaded at runtime startup. Restart the MCP process after credential changes or rotation so the Authorizer snapshot is refreshed. Inject the Agent Token through the Pi / host process environment; do not put it in command-line arguments or commit it to the repository.

## Migration Procedure

1. Back up the legacy database. Do not overwrite or delete it until its contents are no longer needed.
2. Initialize a separate Core database and Credential Registry. Grant each Agent only the minimum required Read / Write Scopes.
3. Enable `core_server` in the local configuration and set independent `core_server.db_path` and registry paths.
4. Inject `HIPPORA_AGENT_TOKEN` into the new MCP process through the host environment.
5. Change the target Agent's MCP server command from `hippora-mcp` to `hippora-core-mcp`, then update tool names and arguments.
6. Validate real calls, especially whether legacy event-ingestion / extraction workflows have been replaced by another component.

**There is no automatic migration from the legacy SQLite schema to the Core schema and no automatic mapping from legacy tools to new tools.** If historical memories are still needed, design a separately validated export / import process while retaining the backup. Never point `core_server.db_path` directly at the legacy database.

## Gate for Removing the Legacy Runtime

The old `cmd/hippora-mcp` remains in this stage. Its removal must be a separate breaking-change stage and must satisfy at least these conditions:

- The new tool contract and client migration guide are stable and have passed real-client acceptance.
- There is an explicit replacement plan for any still-needed legacy capabilities such as ingestion, LLM extraction, Worker, and summaries.
- References to the legacy entry point in repository configs, scripts, and docs have been inventoried.
- The legacy database backup and no-migration boundary are clearly communicated to users.
- The removal commit passes complete CI and does not implicitly change the HTTP runtime or legacy database contents.

This stage does not claim that the user's local Pi configuration has been migrated. The CI acceptance in Stage 6.3.19 is not a substitute for manual acceptance in the actual user environment.

## Automated Validation

- A dedicated test validates the legacy deprecation warning through the stderr logger.
- The legacy command remains part of Go builds; its runtime path and dependencies are not removed.
- The Pi CLI / SDK seven-tool integration, credential rotation, and revocation remain covered by the Stage 6.3.19 script.
- Final Go CI, Race Detector, Vet, and Core MCP Interoperability results must be checked against the GitHub Actions runs for this stage's commit SHA.
