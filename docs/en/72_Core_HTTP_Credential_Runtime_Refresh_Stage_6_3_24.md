# Core HTTP Credential Runtime Refresh and Revocation Semantics — Stage 6.3.24
## Goal
Give the standalone Core HTTP Runtime the same Credential Registry hot-refresh semantics as Core MCP. The service accepts new tokens, rejects rotated or revoked tokens, and recovers after a temporarily invalid registry without restarting.
## Runtime behavior
- Startup uses `NewReloadingFileAuthorizer` to validate the initial Registry; failure aborts before Core SQLite is opened.
- The runtime refreshes its immutable authorization snapshot every second and publishes it atomically.
- After rotation, the old token is rejected after the next refresh; the new token is accepted without restarting HTTP.
- After Subject revocation, its requests are rejected after refresh; unchanged Subjects retain their grants.
- A missing, insecure, malformed, or structurally invalid Registry clears the snapshot immediately and fails closed.
- Authorization recovers on the next successful refresh. Repeated errors are coalesced and recovery is logged once.
- Requests already past authorization are not interrupted; revocation takes effect at the next authorization check.
## Lifecycle
`OpenHTTP` creates a runtime-owned Context and starts the refresh loop. Close cancels and joins the loop before closing Core SQLite; Close is idempotent.
## Difference from Core MCP
Core HTTP carries a Bearer Token on every request, so a new token works after refresh. Core MCP fixes `HIPPORA_AGENT_TOKEN` at child-process startup; adopting a new token still requires updating the host environment and restarting that MCP child process.
## Validation
An invalid startup Registry does not create the Core database. HTTP Handler integration tests cover live rotation, old-token rejection, new-token acceptance, fail-closed behavior on a malformed Registry, and recovery with a valid Registry. Existing Bearer, Scope authorization, and cross-Scope isolation tests remain.
## Boundaries
Refresh interval is one second; under normal local-filesystem conditions rotation / revocation takes effect in approximately one interval. No cross-filesystem strong-consistency guarantee is made, and already-authorized in-flight requests are not terminated. No HTTP API, listen address, database layout, or Legacy HTTP Runtime changes are included.
