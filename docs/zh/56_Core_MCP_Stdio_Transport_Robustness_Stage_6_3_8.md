# Core MCP Stdio Transport Robustness — Stage 6.3.8

## Message framing

- Stdio input is consumed as newline-delimited UTF-8 JSON-RPC messages.
- A message larger than 1 MiB is rejected with a transport error before JSON decoding. The limit is a local defensive bound, not an MCP protocol limit.
- EOF between messages is a clean shutdown. EOF after a partial, unterminated line returns `io.ErrUnexpectedEOF`; incomplete JSON is never processed as a complete message.
- Invalid UTF-8 and invalid JSON lines receive JSON-RPC parse error `-32700`.

## Output integrity

- Responses are serialized as one JSON value followed by exactly one newline.
- Marshal errors, writer errors, and short writes are retained and returned by `Serve`; the server stops rather than silently dropping protocol output.
- The stdout writer is reserved for MCP messages. Process diagnostics belong on stderr.

## Context behavior

- `Serve` checks context cancellation before reading each message and again after a complete message is received.
- The request context continues to be passed to Core API calls.
- A generic blocking `io.Reader` cannot be forcibly interrupted by context cancellation while its `Read` call is blocked. The stdio process lifecycle still uses closing stdin/EOF as the portable shutdown signal.

## Tests

Coverage includes oversized messages, truncated final messages, invalid UTF-8, canceled contexts, writer errors, and short writes. These tests exercise the transport boundary using in-memory readers and writers; they do not claim subprocess-level interoperability.
