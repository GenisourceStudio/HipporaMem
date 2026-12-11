# Core HTTP Runtime Integration — Stage 6.2.5

## Goal and boundary

This stage adds a standalone hippora-core HTTP runtime and connects the Core-backed HTTP API to a real process while leaving the legacy cmd/hippora entry point, API, and default listener unchanged.

- Entry point: go run ./cmd/hippora-core --config /path/to/config.yaml
- Core is disabled by default and requires core_server.enabled: true.
- Core uses a separate SQLite database, defaulting to ~/.hippora/core.db; it never reuses the legacy database.
- The default Core listener is 127.0.0.1:8788.
- Loopback is not an identity boundary. Core API requests still require Bearer authentication.
- The HTTP-only runtime does not start Pi Session Sync, LLM Extraction, or Agent Workers. Those remain responsibilities of the full Agent Orchestrator.

## Configuration

Explicitly enable the Core runtime:

~~~yaml
core_server:
  enabled: true
  addr: "127.0.0.1:8788"
  db_path: "~/.hippora/core.db"
  credential_registry: "~/.hippora/agents.json"
~~~

Relative paths are resolved against the configuration file directory. The credential registry supports ~ expansion. When Core is enabled, addr, db_path, and credential_registry are required. The registry path intentionally has no default, so an apparently configured service cannot silently start without an explicit identity registry.

## Startup order and security boundary

1. Load configuration and require the explicit enable flag.
2. Require a credential registry path.
3. Load and validate the registry through LoadFileAuthorizer. Missing, invalid, insecurely permissioned, or empty registries abort startup.
4. Open the separate Core SQLite WAL database and initialize the Core schema.
5. Inject the non-nil Authorizer into NewCore.
6. Start the independent HTTP listener.
7. On SIGINT/SIGTERM, stop the HTTP listener before closing Core Storage.

Credential validation happens before opening the database or binding the listener. Authentication configuration failures never degrade into anonymous service.

## Runtime composition

~~~text
cmd/hippora-core
  ├── Config (explicit opt-in)
  ├── FileAuthorizer (agents.json)
  ├── Core Runtime
  │    ├── SQLite Core Storage (WAL)
  │    ├── Memory Application
  │    └── Retrieval Application (FTS5)
  └── Core HTTP Server (/api/v2)
~~~

The HTTP-only Core Runtime implements the transport-neutral application.API contract but does not pretend to provide Agent Session Sync; calling Sync returns an explicit unsupported error. A future full Agent Runtime can use the same API boundary for HTTP/MCP.

## Legacy service compatibility

The legacy cmd/hippora command does not gain a Core listener and does not start the new service merely because a core_server section exists in configuration. The legacy server.addr, API routes, and behavior remain unchanged. Start the Core HTTP Runtime explicitly through its separate command.

## Validation coverage

- Core Runtime composition tests cover Memory Create/Get, FTS5 Recall, rejection after Close, and explicit lack of Agent Sync.
- HTTP integration tests cover registry validation before database opening, missing/invalid Bearer token rejection, valid-token authentication, personal-scope writes, and cross-agent scope isolation (a project-scoped credential cannot recall personal memories).
- Config tests cover disabled-by-default behavior, independent listener settings, relative path resolution, and home expansion for the registry.
- CI is the final compilation, test, vet, and Race Detector acceptance gate.
- This stage does not claim live end-to-end Pi Agent integration.
