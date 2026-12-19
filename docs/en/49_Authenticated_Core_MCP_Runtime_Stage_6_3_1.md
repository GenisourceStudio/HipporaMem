# Stage 6.3.1 — Authenticated Core MCP Runtime

## Goal

Add an independent Core MCP stdio entry point. MCP and the Stage 6.2.5 Core HTTP runtime share the Core Application API, SQLite Core database, and Agent Credential Registry. The legacy `cmd/hippora-mcp` remains unchanged until the MCP cutover is accepted.

## Entry point and configuration

Run:

```bash
HIPPORA_AGENT_TOKEN="<provisioned-agent-token>" go run ./cmd/hippora-core-mcp --config ~/.hippora/config.yaml
```

The command reuses `core_server` configuration:

```yaml
core_server:
  enabled: true
  addr: "127.0.0.1:8788"
  db_path: "~/.hippora/core.db"
  credential_registry: "~/.hippora/agents.json"
```

MCP uses stdio and does not bind an HTTP port; `addr` is retained only for shared configuration validation. The Agent token is accepted only through `HIPPORA_AGENT_TOKEN`, never as a command-line argument. Manage credentials with `hippora-credentials`.

## Security model

- MCP authenticates Agents with the same `FileAuthorizer` and SHA-256 token registry as HTTP.
- Tool arguments cannot declare or expand readable scopes. Recall visibility comes exclusively from credential grants.
- Create requires an exact writable-scope grant.
- Get/Delete load the target memory and check its scope before exposing or mutating it.
- Missing authorizer or token causes startup/request handling to fail closed; there is no anonymous fallback.
- MCP stdio is a local process boundary. Tokens are not written to logs or command-line arguments.

## Initial tools

- `hippora_core_recall`
- `hippora_core_create_memory`
- `hippora_core_get_memory`
- `hippora_core_delete_memory`

Update, Archive, Restore, Agent Session Sync, Ingestion, Dreaming, and Consolidation are intentionally excluded for this stage. Their operation semantics will be added and verified in later stages.

## Tests and acceptance

- Resolve the MCP principal using a real Credential Registry.
- Ensure Recall uses only credential-granted scopes.
- Reject Create before calling the Core API when the credential lacks write permission.
- Ensure out-of-scope Get does not return memory content.
- Reject unknown tool argument fields.
- Push CI and PR CI must pass on the latest HEAD, including Race Detector and go vet.

## Non-goals

- Do not replace or remove legacy `cmd/hippora-mcp`.
- Do not change the HTTP runtime or legacy SQLite schema.
- Do not claim real MCP Inspector / Pi Agent client integration in this stage.
