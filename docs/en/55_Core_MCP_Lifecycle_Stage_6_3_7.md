# Core MCP Lifecycle — Stage 6.3.7

## Supported Protocol Version

Core MCP currently implements the legacy MCP lifecycle for protocol version `2024-11-05`. It does not claim support for later stateless protocol revisions. When a client requests another version, the server negotiates and returns the version it actually supports: `2024-11-05`.

## Initialization State

- `initialize` must be the first non-ping request and must contain a non-empty protocol version, a capabilities object, and client implementation information.
- Invalid initialization parameters return JSON-RPC `-32602`.
- A second `initialize` on the same stdio connection returns `-32600`.
- The server accepts `notifications/initialized` only after a successful initialize response; notifications receive no JSON-RPC response.
- `ping` remains available before initialization.
- Until the initialized notification is received, `tools/list` and `tools/call` return `-32600`.

## Shutdown and Transport

The stdio transport is closed by EOF. No protocol-level `shutdown` or `exit` method is invented; unknown methods continue to return `-32601`. This follows the legacy lifecycle specification's transport-driven shutdown model.

## Test Boundary

Tests cover version fallback, invalid initialization, ping before initialization, operational request gating, initialized notification handling, duplicate initialization, and normal EOF. Tests use a fake Core API and do not claim real Agent interoperability.
