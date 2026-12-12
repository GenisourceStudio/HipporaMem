# Stage 6.2.1: HTTP Caller Identity and Scope Authorization Boundary

## Goal

Define a fail-closed caller identity and Scope authorization contract before moving HTTP handlers to the unified Application API. Core GetMemory reads by ID and does not authorize an HTTP caller. The transport must authorize before exposing Core data.

## Contract

- `Authorizer` authenticates a request using trusted transport credentials or local-process identity and resolves a `Principal`.
- `Principal.Subject` is the authenticated subject. `ReadableScopes` and `WritableScopes` are explicit grants.
- Every writable Scope must also be readable.
- Scopes must pass Core Domain validation; duplicate grants are rejected.
- An empty grant set means no access, never unrestricted access.
- Scope matching is exact on `(type, id)`; request bodies and query parameters cannot grant authority.
- A missing Authorizer fails closed with an unauthenticated error. There is no permissive default.

## HTTP Handler Rules

1. Resolve the Principal before processing every protected request.
2. Recall passes only Principal.ReadableScopes to the Application API; client-supplied VisibleScopes are ignored.
3. After GetMemory, verify that Memory.Scope is in Principal.ReadableScopes. Return a uniform not-found response for out-of-scope IDs.
4. CreateMemory requires the target Scope to be in WritableScopes.
5. Update / Archive / Restore / Delete first load the target Memory and verify its actual Scope is writable. A caller-supplied Scope must never override the stored Scope.
6. Authorization failures must not invoke the Application API.

## Stage Boundary

This stage adds only the authorization contract and unit tests. It does not switch existing HTTP routes, replace the legacy Runtime, or provide a concrete token, loopback, or IPC authentication implementation. Stage 6.2.2 will wire this contract into the new Core HTTP handlers. The production service entry point must configure a real Authorizer explicitly; it must not use a test Authorizer or implicitly trust caller-controlled headers.

## Validation

Tests cover a missing Authorizer, empty and invalid scopes, duplicate scopes, write grants outside readable grants, exact Scope matching, and authentication error propagation.
