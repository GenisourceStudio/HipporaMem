# Stage 6.2.2: Core-backed HTTP API

## Goal

Add an independent Core HTTP surface backed by Stage 6.1's `application.API`, applying the fail-closed authorization contract from Stage 6.2.1 to every protected request. This stage does not replace the legacy HTTP server or production entry point.

## Routes

| Route | Method | Purpose |
|---|---|---|
| `/api/v2/memories` | POST | Create a Memory |
| `/api/v2/memories/{id}` | GET | Read a Memory by ID |
| `/api/v2/memories/{id}` | PATCH | Update a Memory |
| `/api/v2/memories/{id}` | DELETE | Soft Delete |
| `/api/v2/memories/{id}?action=archive` | POST | Archive |
| `/api/v2/memories/{id}?action=restore` | POST | Restore |
| `/api/v2/recall` | POST | Scope-filtered Recall |

Write operations use the `Idempotency-Key` header and rely on the Core Operation Ledger for idempotency.

## Authorization

- Resolve an Authorizer Principal before every Memory or Recall request.
- Recall VisibleScopes are derived exclusively from Principal.ReadableScopes. The request body cannot supply authorization scopes.
- Create requires a write grant for its target Scope.
- GetMemory reads by ID, then the HTTP layer checks the actual Memory.Scope. Out-of-scope IDs return a uniform 404.
- Update / Archive / Restore / Delete load the target Memory and verify its actual Scope is writable before invoking a mutation API.
- Scope is not mutable through update requests. Unknown JSON fields are rejected to prevent caller-supplied authorization fields.
- Missing Authorizer, invalid identity, or incomplete grants fail closed.

## Compatibility and Cutover Boundary

- The new handler is independently constructed with `NewCore(application.API, Authorizer, logger)`.
- The new surface uses `/api/v2` to avoid conflicting with the still-running legacy `/api/v1` contract.
- The legacy `Server`, Event Ingestion, Worker, old Runtime, and `cmd/hippora` entry point remain unchanged in this stage.
- No production Authorizer is provided, and the new Core handler is not exposed on the production listener. A nil or test Authorizer must never be used in production.
- Production entry-point cutover and legacy Runtime cleanup follow after selecting a trusted local identity mechanism.

## Test Coverage

- A nil Authorizer returns 401 without calling Core.
- Request bodies cannot inject VisibleScopes.
- Recall receives only Principal.ReadableScopes.
- Create without a write grant returns 403 without calling Core.
- Get / Update check the actual Memory.Scope; out-of-scope reads and writes do not expose Memory.
- Existing legacy HTTP tests remain in place to guard the old path during this additive stage.
