# Core MCP Error Semantics and Security Boundaries — Stage 6.3.5

## Protocol error semantics

The Core MCP stdio runtime performs basic JSON-RPC request validation:

- Unparseable JSON lines return JSON-RPC `-32700` (parse error) with a null response ID.
- A JSON-RPC version other than `2.0`, or a missing method, returns `-32600` (invalid request).
- Invalid `tools/call` params return `-32602` (invalid params).
- Tool execution failures remain MCP tool results with `isError: true`.
- Notifications without an ID receive no response.

## Security boundaries

- Authentication failures return only the generic `authentication failed` message; tokens and credential parsing details are not echoed.
- Unauthorized Memory access never returns Memory content. Get uses generic not-found semantics for an inaccessible scope.
- Tool argument errors remain distinct from JSON-RPC transport/protocol errors.
- Authorization continues to be determined by principal grants in the credential registry.

## Test coverage

New stdio protocol tests cover malformed JSON, an unsupported JSON-RPC version, a missing method, silent notification handling, and an invalid token. Existing tool-schema, mutation Serve-path, and read/write-scope tests remain in place.

## Boundary

Tests use a local credential registry and a fake Core API; they do not claim integration with a real Agent client. The legacy MCP command is unchanged, and PR #29 remains open without automatic merging.
