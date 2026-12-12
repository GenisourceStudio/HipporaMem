# Core MCP Protocol Boundary Acceptance — Stage 6.3.12

## Acceptance Goal

Verify the Core MCP JSON-RPC stdio boundary, with particular attention to distinguishing malformed JSON syntax from structurally invalid JSON-RPC requests.

## Request Parsing and Error Classification

- Invalid UTF-8 or malformed JSON text returns JSON-RPC Parse Error (-32700).
- A syntactically valid JSON value that is not an object (array, string, number, or null) returns Invalid Request (-32600).
- An object with wrongly typed protocol fields, a missing jsonrpc / method field, or an unsupported JSON-RPC version returns Invalid Request (-32600).
- For structurally invalid requests, preserve the ID when it is a valid JSON-RPC request ID; use null for missing or invalid IDs.
- Notifications produce no response; ordinary requests receive responses correlated with their request IDs.

## Regression Coverage

Automated tests cover malformed JSON, an invalid protocol version, a missing method, non-object JSON values such as arrays/strings/numbers, and a wrongly typed protocol field with a valid ID. Existing initialize, initialized, ping, tool-call, authorization, and subprocess stdio tests remain regression gates.

## Acceptance Boundary

This stage verifies the JSON-RPC stdio message boundary currently supported by Core MCP. It does not add protocol versions, Resources / Prompts capabilities, and does not claim real Agent interoperability. Live Pi integration is reserved for Stage 6.3.13.
