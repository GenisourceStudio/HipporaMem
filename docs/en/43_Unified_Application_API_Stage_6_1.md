# Stage 6.1 — Unified Application API

## Decision

Introduce one transport-neutral Application API shared by HTTP, MCP, CLI and future local clients. Transport packages must not construct Core services, repositories, SQLite adapters, Agent Runtime or model providers.

## Initial surface

The contract covers memory create/get/update/archive/restore/logical-delete, multi-route Recall and Agent Session Sync. Consolidation lifecycle is intentionally excluded until request, approval and execution semantics are unified.

The Composition Root implements the contract and owns lifecycle checks. Core Application services remain internal implementation details.

## Security boundary

Core GetMemory and Recall do not yet implement caller authorization. This is a trusted-process internal contract, not an authenticated public API. HTTP/MCP cutover must resolve caller identity and visible scopes first; omitted scope must never mean unrestricted access.

## Acceptance scope

- The interface depends on no HTTP, MCP or concrete Adapter.
- The Composition Root satisfies it through a compile-time assertion.
- Calls are rejected after Orchestrator.Close.
- HTTP/MCP are not switched and legacy Runtime/Schema are not removed in this stage.
