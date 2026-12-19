# Core MCP Credential Runtime Refresh and Revocation Semantics — Stage 6.3.23

## Goal

Allow a long-running Core MCP process to refresh its authorization snapshot when the Credential Registry changes. Rotation and revocation no longer depend on restarting the old process for the old credential to become invalid, while the per-process Agent Token boundary remains explicit.

## Runtime Model

Core MCP has two separate pieces of state:

1. **Process Token**: `HIPPORA_AGENT_TOKEN` is read at process startup and remains fixed as the Agent identity represented by that MCP process. It is not derived from the Registry and is not replaced automatically at runtime.
2. **Authorization Snapshot**: Token digests and Scope grants for all Registry subjects are periodically loaded through `ReloadingFileAuthorizer` and switched atomically as an immutable snapshot.

Every MCP tool call resolves the process Token against the current Authorizer snapshot. Once a snapshot is refreshed, the old Token is checked against the new Registry.

## Refresh Rules

- At startup, the Registry is strictly loaded and validated once. Startup fails if the initial load is invalid.
- While the runtime is running, the Registry is refreshed every **1 second**.
- After a successful rotation / revocation write, the old Token becomes invalid no later than the next refresh attempt (normally within approximately 1 second under ordinary filesystem conditions).
- Other Agents' unchanged Tokens and Scope grants remain valid in the new snapshot.
- If the Registry disappears, has insecure permissions, contains invalid JSON, or exceeds the size limits, the active snapshot is cleared immediately and all authentication fails closed.
- Once the Registry is valid again, the next refresh restores authorization without restarting the MCP process.
- Repeated identical refresh errors are coalesced in logs; recovery is logged once.

## Client Behavior After Rotation

**Hot Registry refresh does not mean hot replacement of the process Token.**

When an Agent Token is rotated:

1. The Registry is atomically updated with the new Token digest; the old Token becomes invalid after the next MCP refresh.
2. The current MCP process still holds its startup `HIPPORA_AGENT_TOKEN`, so its calls are rejected.
3. The host must inject the new Token into that Agent's process environment and restart that Agent's MCP child process.
4. The new process loads the new Token and current Registry, then resumes service.

Rotation therefore has explicit semantics: **rapid invalidation of the old Token, with restart required to adopt the new Token**.

When a Subject is revoked, its running MCP process loses access after the next refresh. Other Subjects' independent processes are unaffected. A tool call that already passed authorization is not interrupted; the revocation boundary is the next authorization check.

## Implementation and Tests

- Adds `ReloadingFileAuthorizer`, which atomically swaps immutable authorization snapshots using `atomic.Pointer`.
- A failed `Refresh()` clears the old snapshot so stale permissions are never used after a refresh error.
- `Run(ctx, interval, onState)` manages periodic refresh under the MCP Runtime Context and stops automatically on shutdown.
- Tests cover rotation, revocation, unaffected Agents, fail-closed refresh errors, Registry recovery, background refresh, error-log coalescing, and Context cancellation.
- The real Pi CLI / SDK integration from Stage 6.3.19 and credential lifecycle subprocess tests from Stage 6.3.16 remain regression gates.

## Explicit Non-Goals

- The current process `HIPPORA_AGENT_TOKEN` is not hot-replaced.
- A tool call that already passed authorization is not interrupted.
- This is not a cross-filesystem strongly consistent revocation guarantee; authorization can lag by up to approximately one refresh interval.
- The Core HTTP Runtime continues to use its startup-loaded FileAuthorizer snapshot in this stage; periodic refresh is wired only into the Core MCP stdio Runtime.
