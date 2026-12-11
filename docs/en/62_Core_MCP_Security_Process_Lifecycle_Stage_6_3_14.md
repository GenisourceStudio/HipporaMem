# Core MCP Security and Process Lifecycle Acceptance — Stage 6.3.14

## Acceptance Goal

Verify the standalone Core MCP stdio process on clean shutdown, transport failure, and credential failure, and ensure Agent Tokens never enter protocol output or diagnostic logs.

## Credential and Configuration Boundaries

- Inject the Agent Token through the `HIPPORA_AGENT_TOKEN` process environment variable; never put it in command-line arguments.
- Keep the Credential Registry in a private directory accessible only to the current user; provisioning uses restricted file permissions.
- Core MCP validates configuration, the token, and the Credential Registry before opening the Core SQLite Runtime.
- Authentication failures return the generic `authentication failed` message to the MCP client, without exposing the raw token or internal credential details.
- Never write tokens, registry contents, or the full process environment to logs, tickets, or version control.

## stdio and Process Lifecycle

- stdout is reserved for MCP JSON-RPC messages; startup diagnostics and process errors go to stderr.
- A clean EOF exits normally without emitting extra protocol output.
- Truncated/oversized messages and stdout write failures are surfaced as transport errors.
- The Runtime is closed by a defer at the end of the `run` lifecycle, including when Serve returns an error.
- Startup validation failures must not create or open the Core database.

## Automated Coverage

Tests for `cmd/hippora-core-mcp` cover:

1. Subprocess stdout/stderr separation and JSON-RPC response framing.
2. Non-zero exit with empty stdout when the token is missing.
3. Failure on an unreadable Credential Registry before Runtime is opened.
4. Token absence from stdout and stderr on authentication failure; the client receives only a generic error.
5. Normal exit on clean EOF and the Runtime close path after truncated stdio input returns an error.

These tests do not claim signal-driven graceful cancellation. The current stdio read is blocking; context cancellation alone cannot interrupt a Reader that is already blocked. Signal/cancellation propagation requires a separate transport lifecycle design.

## Out of Scope

This stage does not claim to implement a process supervisor, automatic restart, cross-platform service management, OS keychain integration, or real Pi/LLM inference validation. Production deployments should use user-level permissions, private directories, and controlled environment-variable injection.
