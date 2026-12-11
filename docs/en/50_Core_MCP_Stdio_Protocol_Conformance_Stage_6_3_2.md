# Stage 6.3.2 — Core MCP stdio Protocol Conformance

## Goal

Add protocol-level stdio regression coverage for the authenticated Core MCP runtime from Stage 6.3.1, and align tool execution failures with MCP Tool Result semantics.

## Protocol behavior

- `initialize` returns the protocol version, capabilities, and server information.
- Notifications without an ID, including `notifications/initialized`, never produce a response.
- `ping` returns an empty result.
- `tools/list` advertises the four currently authorized Core tools.
- Successful `tools/call` invocations return `content`.
- Tool execution failures (authentication, scope denial, business validation, and unknown tools) return an MCP Tool Result with `isError: true` and textual error content, rather than a JSON-RPC protocol error.
- Invalid `tools/call` RPC parameters still return JSON-RPC `-32602 Invalid params`.
- Unknown JSON-RPC methods still return `-32601 Method not found`.

## Test coverage

Tests exercise the real `CoreServer.Serve` stdio boundary with newline-delimited JSON-RPC messages:

- initialize → initialized notification → ping → tools/list → tools/call.
- Notifications produce no response while subsequent requests continue normally.
- Tool execution failures use an `isError` result.
- Successful tool calls return standard content.
- Invalid RPC parameters return `-32602`.
- Every output line is independently valid JSON.

Tests use a temporary Credential Registry and a fake Core API; no external service is required.

## Scope boundaries

- The legacy `cmd/hippora-mcp` entrypoint remains unchanged.
- No Core API, SQLite schema, or Credential Registry format changes.
- This stage does not claim real Pi Agent or MCP Inspector interoperability testing.
- PR #29 remains open and is not merged by this stage.
