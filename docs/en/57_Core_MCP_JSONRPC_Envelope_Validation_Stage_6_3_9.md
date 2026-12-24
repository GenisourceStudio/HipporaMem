# Core MCP JSON-RPC Envelope Validation — Stage 6.3.9

## Request and Notification Boundary

- A message is classified as a request or notification only when `jsonrpc == "2.0"` and method is non-empty.
- Messages missing the JSON-RPC version or method return JSON-RPC `-32600`, even without an ID; they are not silently discarded as notifications.
- A valid notification has no ID and never receives a response.
- Unknown but well-formed notifications are ignored without a response and without changing lifecycle state.
- `notifications/initialized` changes initialization state only after initialize has been successfully processed.

## Request ID Validation

- Accept JSON-RPC 2.0 string, number, and null IDs.
- Array, object, boolean, and other ID types are invalid requests. They receive `-32600` with a null response ID.
- An invalid request envelope with an otherwise valid ID preserves that ID in the error response.

## Test Boundary

Coverage includes malformed envelopes without IDs, invalid ID types, valid unknown notifications, initialized-notification lifecycle gating, and tools/list after initialization. Tests still use in-memory streams and a fake Core API; they do not claim real Agent interoperability.
