# Core MCP Delete Authorization Boundary — Stage 6.3.15

## Goal

Complete the MCP delete tool's Scope authorization acceptance and ensure deletion follows the same read/write boundary as Create, Update, Archive, and Restore.

## Acceptance Rules

- A credential may delete a Memory only when it has both read and write grants for that Memory's Scope.
- Read-only credentials must not delete.
- Credentials granted read/write access only to another Scope must not delete.
- A missing idempotency key must be rejected before calling the Core API.
- Unauthorized requests must never reach the Core API.

## Automated Coverage

Tests cover a read-only principal, a writer for a different Scope, an authorized writer, and a request without an idempotency key. A fake MCP Core API verifies that authorization rejection occurs before the application API is invoked; this is not presented as a real database or real Agent integration test.

## Scope

This stage adds regression coverage for Delete Memory authorization only. It does not change authorization policy, protocol behavior, or the storage schema.
