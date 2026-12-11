# Real Pi Agent Integration Acceptance — Stage 6.3.19

## Acceptance Goal

Use the published Pi CLI and Pi SDK—not only a generic MCP Inspector—to verify Pi's own MCP configuration loading, stdio connection, tool discovery, tool wrappers, and real Core MCP calls.

This stage does not invoke a live LLM inference API. It proves integration with Pi's real MCP client/SDK, not autonomous Agent reasoning or a manual test on the user's local Pi installation.

## Automated Acceptance

`scripts/test-core-mcp-pi.sh` runs in isolated temporary directories:

1. Creates a private Credential Registry, a personal-Scope credential, an isolated Core SQLite configuration, and builds `hippora-core-mcp`.
2. Installs the pinned `@earendil-works/pi-coding-agent@1.9.0` package into a temporary directory. `PI_CODING_AGENT_DIR` points Pi to an isolated agent configuration directory, so the user's Pi configuration is neither read nor modified.
3. Writes a real Pi `mcp.json` stdio configuration with an `HIPPORA_AGENT_TOKEN` environment-variable placeholder.
4. Runs `pi mcp list --json` and asserts that Pi CLI reports the server connected and discovers exactly the seven Core MCP tools.
5. Creates a Pi SDK Session, loads the built-in `createMcpExtension()`, verifies that all seven SDK-registered tools are callable, and directly executes the ToolDefinitions exposed by Pi's MCP extension. The test captures the actual Pi `StdioTransport` instances and explicitly closes each transport process before disposing its Session.
6. Through Pi's own MCP StdioTransport / McpClient / input-schema adaptation path, executes Create, Get, Recall, Update, Archive, Restore, and Delete. It verifies that a personal-only credential cannot write to an unauthorized Project Scope.
7. Closes the old Pi Session, rotates the credential, and starts fresh Pi Sessions to verify that the old token is rejected and the rotated token accepted. After revocation, it verifies that the revoked token is rejected while another Agent's credential remains valid.

All Core MCP subprocesses, Pi configuration, databases, tokens, and logs stay inside CI temporary directories and are removed afterward. The script never prints raw Agent Tokens.

## Pi Tool Execution Boundary

The SDK test directly executes ToolDefinitions registered by Pi's MCP extension. It does not generate model tool calls and does not invoke a live LLM API. Pi SDK's `AgentSession.dispose()` is not the same as the host interactive mode's `session_shutdown` event, so the test explicitly closes its captured Pi stdio transports to avoid leaving MCP child processes behind. This validates the production Pi MCP extension's StdioTransport, McpClient, schema adaptation, and the Core MCP authorization/business path, but it is not a substitute for a full model-inference test.

Core MCP currently exposes Tools only; Resources and Prompts are outside this stage's scope.

## Manual Acceptance on a Local Pi Installation

A one-time check in the actual Pi environment is still recommended:

- Add the local `hippora-core-mcp` binary, Core configuration, and Agent Token to Pi's `mcp.json`.
- Start Pi and run `/mcp` to inspect the `hippora-core` connection and its seven tools.
- In a real Agent session, trigger Recall and Create/Get/Update calls to verify the model tool-call path, user approval, and UI presentation.

CI cannot access the user's local Pi configuration, session directory, or live model service, so this manual check is not marked as completed.
