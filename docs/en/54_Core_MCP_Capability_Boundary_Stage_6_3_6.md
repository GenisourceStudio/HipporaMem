# Core MCP Capability Boundary — Stage 6.3.6

## Capability Declaration

Core MCP currently implements only the MCP Tools capability. Its initialize response therefore advertises only `tools`. It does not advertise Resources, Prompts, Logging, Completions, or other optional capabilities that are not implemented.

## Unsupported Methods

Unimplemented methods such as `resources/list`, `resources/read`, and `prompts/list` return JSON-RPC `-32601` (method not found). The server does not disguise unsupported capabilities as empty lists or expose implicit resource access paths.

## Test Boundary

Protocol-level coverage verifies that:
- initialize advertises only the tools capability;
- resources/list, resources/read, and prompts/list return method-not-found;
- the existing tools/list and tools/call paths remain unchanged.

## Future Work

Resources and Prompts should be designed independently after their URI model, read authorization, data-redaction rules, and lifecycle semantics are explicit. Until then, they remain unadvertised and unimplemented. Tests use a fake Core API and do not claim interoperability testing with a real MCP client. PR #29 remains open and is not merged automatically.
