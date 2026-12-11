# Core MCP Real Client Interoperability — Stage 6.3.13

## Acceptance Goal

Connect an independent, real MCP client process to `hippora-core-mcp` and verify stdio transport, the Initialize handshake, tool discovery, and core memory operations. This stage uses the official MCP Inspector CLI as the protocol client; Go fake clients and hand-written JSON-RPC tests are not substitutes for client interoperability.

## Automated End-to-End Acceptance

`scripts/test-core-mcp-inspector.sh` performs the following in a temporary directory:

1. Creates a private Agent Credential Registry and provisions a temporary credential with Personal Scope read/write grants only.
2. Writes an isolated Core configuration and builds the `hippora-core-mcp` executable.
3. Uses MCP Inspector CLI to spawn the server over a real stdio transport, complete Initialize, and verify server identity and negotiated protocol version.
4. Uses `tools/list` to verify Create / Get / Recall tool discovery.
5. Uses independent client connections to call Create Memory, Get Memory, and Recall, verifying that the created memory can be read back.
6. Each Inspector invocation opens a fresh connection and shuts down its server subprocess. Credentials and test data remain in the temporary directory.

CI pins `@modelcontextprotocol/inspector@2.18.0` and uses the supported Node.js 24.22.1 release. No live LLM API key is required.

## Manual Pi Connection Check

Pi's built-in MCP support can launch the server over stdio. Example configuration (replace binary paths with the actual local paths):

```json
{
  "mcpServers": {
    "hippora-core": {
      "command": "/absolute/path/to/hippora-core-mcp",
      "args": ["--config", "/absolute/path/to/config.yaml"],
      "env": {
        "HIPPORA_AGENT_TOKEN": "${HIPPORA_AGENT_TOKEN}"
      }
    }
  }
}
```

Set `HIPPORA_AGENT_TOKEN` to an Agent Token provisioned in the Credential Registry, start Pi, and run `/mcp` to inspect the connection and discovered tools. This is a manual local acceptance step; the repeatable CI interoperability gate is provided by MCP Inspector.

## Acceptance Boundary

This stage verifies protocol interoperability, tool discovery, and memory read/write operations between an independent MCP client and Core MCP. It does not claim autonomous Agent reasoning with a live LLM or a manual verification in the user's local Pi environment. Resources and Prompts remain outside the currently supported Core MCP surface.
