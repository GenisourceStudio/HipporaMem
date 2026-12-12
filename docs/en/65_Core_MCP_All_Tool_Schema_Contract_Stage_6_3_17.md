# Core MCP Complete Tool Schema Contract Acceptance — Stage 6.3.17

## Goal

Add unified regression coverage for the input JSON Schemas of all seven Core MCP tools, keeping the contract advertised to MCP clients aligned with the server's parameter parser.

## Covered Tools

- `hippora_core_recall`
- `hippora_core_create_memory`
- `hippora_core_get_memory`
- `hippora_core_update_memory`
- `hippora_core_archive_memory`
- `hippora_core_restore_memory`
- `hippora_core_delete_memory`

## Acceptance Rules

- All seven tools must be present and have unique names.
- Every top-level input schema must declare an object and set `additionalProperties: false`.
- Assert the exact required-field set and property names/types for each tool so accidental additions, removals, or loosened parameters are detected.
- The nested Create Memory Scope schema must also reject unknown fields; its type must be a supported enum value and must be required.

## Automated Coverage

Extend the tool-contract test in `internal/mcp/core_server_test.go` to assert against the actual Tool definitions returned by the server. This stage adds contract regression tests only; it does not change tool behavior, JSON Schemas, or authorization policy.
