# Core MCP Memory Mutation Tools — Stage 6.3.3

## Scope

This stage extends the standalone Core MCP stdio runtime with three tools:

- `hippora_core_update_memory`
- `hippora_core_archive_memory`
- `hippora_core_restore_memory`

Existing Create, Recall, Get, and Delete behavior remains unchanged.

## Authorization

Each mutation first loads the target Memory through the Core API, then requires the principal to hold both read and write grants for that Memory's Scope. An authorization failure never reaches the mutation API. Tool arguments cannot declare or expand authorization scopes.

Update accepts only explicitly supplied mutable fields and requires `memory_id` and `idempotency_key`. Archive and Restore require the same identifiers. State transitions, idempotency conflicts, Memory validation, and vector-index synchronization remain owned by the Core application service.

## Test Coverage

- An Agent with a write grant can Update, Archive, and Restore.
- An Agent with read-only access cannot perform these mutations.
- Mutations are rejected when the target Memory is outside the granted Scope.
- tools/list advertises the expanded tool catalog.
- Existing stdio lifecycle and malformed-params tests remain in place.

## Boundaries and Deferred Work

- The legacy `cmd/hippora-mcp` is unchanged.
- The default Agent connection entry point is not switched.
- This stage does not claim real Pi Agent or MCP Inspector integration testing.
- PR #29 remains open and is not merged in this stage.
