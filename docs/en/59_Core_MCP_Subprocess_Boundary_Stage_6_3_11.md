# Core MCP Subprocess Boundary Contract — Stage 6.3.11

## Verification Goals

Stage 6.3.10 covered the testable `run()` lifecycle. This stage re-executes the entry point in a Go test subprocess to verify operating-system standard-stream and exit-code boundaries.

## Standard Stream Isolation

- stdout contains only MCP JSON-RPC line responses; startup logs and diagnostics must not leak into it.
- stderr carries startup logs and startup-failure diagnostics.
- After initialize and the initialized notification, a ping request produces two valid JSON-RPC responses; the notification itself produces none.
- After the real `main()` returns, the child test entry point exits directly with status zero so the Go testing framework cannot append its `PASS` summary to stdout and contaminate the MCP protocol stream.

## Exit Codes

- A clean EOF exits the child process with status zero.
- A missing Agent token exits non-zero, reports the diagnostic on stderr, and leaves stdout empty.

## Scope Limitations

The tests launch the current Go test binary as a child and invoke the real `main()`. They cover standard-stream and process-exit contracts, not installation of a separately built release binary or real Agent / MCP Inspector interoperability.
