# Core MCP Tool Contract and Protocol Tests — Stage 6.3.4

## Scope

This stage adds protocol-level contract coverage for the Memory Update, Archive, and Restore tools introduced in Stage 6.3.3. It adds no business API and does not change Core state-transition rules.

## Contract coverage

- Verify all three mutation tools are present in the advertised catalog.
- Require strict object schemas with undeclared properties rejected.
- Require both memory_id and idempotency_key.
- Verify the Update schema exposes the supported mutable fields.
- Exercise Update, Archive, and Restore through the stdio Serve path.
- Verify unknown fields and missing idempotency keys produce MCP tool errors rather than JSON-RPC transport errors.

## Security boundary

Argument parsing remains in the Core MCP adapter. Business state transitions, idempotency, and storage consistency remain owned by the Core application service. Authorization continues to use read/write grants from the credential registry; a tool schema is not an authorization mechanism.

## Acceptance boundary

Tests use a fake Core API and a local credential registry. They do not claim real Pi Agent or MCP Inspector integration. The legacy MCP command remains unchanged, and PR #29 stays open without automatic merging.
